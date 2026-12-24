package fills_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fills"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fills/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round9-fills", App: "fills", List: fills.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			flags := root.PersistentFlags()
			flags.String("org", "", "the organization")
			flags.String("team", "", "the team")
			flags.String("slug", "", "project slug")
			flags.String("target", "main", "where to")
			return cmdlist.Mount(root, (&app{r}).code(), o)
		},
		Resolve: Resolve(), Token: "tok-sentinel-r9f", Probes: fillsProbes(), Steps: slices.Concat(fillsObjects(), fillsFlags(), fillsUnread(), fillsAsked(), fillsRuns()),
	})
}

// app is the app's own settings, by APP_<name> in the run's environment.
type app struct{ r *h.Run }

// typed is what a root flag gives. One given empty is a mistake.
func typed(c *commands.Ctx, flag string) (value string, given bool, err error) {
	value = c.RootFlag(flag)
	if given = c.Cmd.Flags().Changed(flag); given && value == "" {
		return "", true, commands.Missing("a value of --" + flag)
	}
	return value, given, nil
}

func (a *app) org(c *commands.Ctx) (commands.ID, error) {
	if v, given, err := typed(c, "org"); given {
		return commands.ID(v), err
	}
	switch v := a.r.Env("APP_org"); v {
	case "":
	case "offline":
		return "", commands.ErrDryRun
	case "locked":
		return "half", errors.New("the store is locked")
	case "signed-out":
		return "", commands.Exit(3, "unauthenticated", "sign in first")
	default:
		return commands.ID(v), nil
	}
	return me(c)
}

func me(c *commands.Ctx) (commands.ID, error) {
	found, err := commands.Lookup(c, cmdlist.MyselfOp, cmdlist.MyselfVars{})
	if err != nil {
		return "", err
	}
	return found.Me.ID, nil
}

func (a *app) team(c *commands.Ctx) (commands.ID, error) {
	if v, given, err := typed(c, "team"); given {
		return commands.ID(v), err
	}
	org, err := a.org(c)
	if err != nil {
		return "", err
	}
	found, err := commands.Lookup(c, cmdlist.OrgTeamOp, cmdlist.OrgTeamVars{Org: org})
	if err != nil {
		return "", err
	}
	if found.T == nil {
		return "", fmt.Errorf("pass --team: %w", commands.ErrNotSet)
	}
	return found.T.ID, nil
}

func (a *app) project(c *commands.Ctx) (commands.ID, error) {
	slug, given, err := typed(c, "slug")
	if err != nil {
		return "", err
	}
	if !given {
		return "", fmt.Errorf("pass --slug: %w", commands.ErrNotSet)
	}
	team, err := a.team(c)
	if err != nil {
		return "", err
	}
	found, err := commands.Lookup(c, cmdlist.TeamProjectOp, cmdlist.TeamProjectVars{Team: team, Slug: slug})
	if err != nil {
		return "", err
	}
	return found.ProjectOf.ID, nil
}

func (a *app) code() cmdlist.Code {
	set := func(name, otherwise string) func(*commands.Ctx) (commands.ID, error) {
		return func(*commands.Ctx) (commands.ID, error) {
			if v := a.r.Env("APP_" + name); v != "" {
				return commands.ID(v), nil
			}
			if otherwise == "" {
				return "", fmt.Errorf("pass --%s: %w", name, commands.ErrNotSet)
			}
			return commands.ID(otherwise), nil
		}
	}
	target := func(c *commands.Ctx) (string, error) { return c.RootFlag("target"), nil }
	return cmdlist.Code{
		OrgID: a.org, TeamID: a.team, ProjectID: a.project, MyID: me, StationID: set("station", ""), StationOrHD: set("station", "hd"), Zone: set("zone", ""),
		CrewID: func(c *commands.Ctx) (commands.ID, error) {
			org, err := a.org(c)
			if err != nil {
				return "", err
			}
			found, err := commands.Lookup(c, cmdlist.OrgCrewOp, cmdlist.OrgCrewVars{Org: &org})
			if err != nil {
				return "", err
			}
			return found.C.ID, nil
		},
		Target: func(c *commands.Ctx) (commands.ID, error) { slug, err := target(c); return commands.ID(slug), err },
		TargetStation: func(c *commands.Ctx) (commands.ID, error) {
			slug, err := target(c)
			if err != nil {
				return "", err
			}
			found, err := commands.Lookup(c, cmdlist.StationOp, cmdlist.StationVars{Slug: slug})
			if err != nil {
				return "", err
			}
			return found.StationBySlug.ID, nil
		},
	}
}
