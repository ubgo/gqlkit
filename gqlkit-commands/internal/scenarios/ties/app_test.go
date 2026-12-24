package ties_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/ties"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/ties/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pin is a secret a person types.
const pin = "maple-river"

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Unswept: unswept, Allowed: sweepAllows, Name: "round8-ties", App: "ties", List: ties.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			root.PersistentFlags().StringP("workspace", "w", "", "workspace id (looked up when left out)")
			root.PersistentFlags().String("project", "", "project slug")
			root.PersistentFlags().String("team", "", "team id")
			return cmdlist.Mount(root, code(r), o)
		},
		Resolve: Resolve(), InSecrets: map[string]string{"pin": pin}, OutSecrets: map[string]string{"vault": Vault}, Token: "tok-sentinel-r8t",
		Probes: tiesProbes(), Steps: slices.Concat(tiesFills(), tiesFinds(), tiesRuns()),
	})
}

func code(r *h.Run) cmdlist.Code {
	workspace := func(c *commands.Ctx) (commands.ID, error) { return workspaceID(c, r.Env("APP_workspace")) }
	return cmdlist.Code{
		WorkspaceID: workspace,
		ProjectID: func(c *commands.Ctx) (commands.ID, error) {
			return projectID(c, workspace)
		},
		TeamProjectID: func(c *commands.Ctx) (commands.ID, error) {
			team := c.RootFlag("team")
			if team == "" {
				return "", commands.ErrNotSet
			}
			return projectID(c, func(*commands.Ctx) (commands.ID, error) { return commands.ID(team), nil })
		},
		IsLast: func(a cmdlist.DropArgs) bool { return a.ID == "last" },
		PathFact: func(c *commands.Ctx) (string, error) {
			found, err := commands.Lookup(c, cmdlist.PathOp, cmdlist.PathVars{})
			if err != nil {
				return "", err
			}
			return found.Facts.Path, nil
		},
		BlobFact: func(c *commands.Ctx) (json.RawMessage, error) {
			found, err := commands.Lookup(c, cmdlist.PathOp, cmdlist.PathVars{})
			if err != nil {
				return nil, err
			}
			return json.RawMessage(found.Facts.Path), nil
		},
		WordFact: func(c *commands.Ctx) (string, error) {
			found, err := commands.Lookup(c, cmdlist.WordOp, cmdlist.WordVars{})
			if err != nil {
				return "", err
			}
			c.MarkSecret(found.Facts.Word)
			return found.Facts.Word, nil
		},
		WhoCommand: func(c *commands.Ctx, _ cmdlist.WhoInput) error {
			for range 2 {
				id, err := workspace(c)
				if err != nil {
					return err
				}
				_, _ = fmt.Fprintln(c.Stdout, id)
			}
			if c.RootFlag("team") == "" {
				return commands.Missing("--team")
			}
			return nil
		},
	}
}

// workspaceID is --workspace, the app's own setting, or the key's workspace.
func workspaceID(c *commands.Ctx, setting string) (commands.ID, error) {
	const flag = "workspace"
	if c.Cmd.Flags().Changed(flag) {
		if id := c.RootFlag(flag); id != "" {
			return commands.ID(id), nil
		}
		return "", commands.Missing("a value of --workspace")
	}
	switch setting {
	case "":
	case "locked":
		return "", errors.New("the store is locked")
	default:
		return commands.ID(setting), nil
	}
	key, err := commands.Lookup(c, cmdlist.OwnKeyOp, cmdlist.OwnKeyVars{})
	if err != nil {
		return "", err
	}
	if key.CurrentKey == nil {
		return "", fmt.Errorf("pass --workspace: %w", commands.ErrNotSet)
	}
	return key.CurrentKey.WorkspaceID, nil
}

func projectID(c *commands.Ctx, workspace func(*commands.Ctx) (commands.ID, error)) (commands.ID, error) {
	slug := c.RootFlag("project")
	if slug == "" {
		return "", fmt.Errorf("pass --project: %w", commands.ErrNotSet)
	}
	in, err := workspace(c)
	if err != nil {
		return "", err
	}
	found, err := commands.Lookup(c, cmdlist.ProjectBySlugOp, cmdlist.ProjectBySlugVars{Workspace: in, Project: slug})
	if err != nil {
		return "", err
	}
	if found.Project == nil {
		return "", commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no project "+slug)
	}
	return found.Project.ID, nil
}
