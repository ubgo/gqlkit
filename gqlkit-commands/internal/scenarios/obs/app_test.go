package obs_test

import (
	"fmt"
	"io"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/obs"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/obs/cmdlist"
	every "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/obs/cmdlist_every"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// typed is a secret a person types.
const typed = "saffron-kettle"

func TestScenario(t *testing.T) {
	lists := obs.Lists()
	h.Play(t, &h.Scenario{
		Allowed: sweepAllows, Name: "round8-obs", App: "obs", List: lists[0], Mount: mount, Resolve: Resolve, InSecrets: map[string]string{"typed": typed},
		OutSecrets: map[string]string{"scope": Scope, "setting": Setting, "robot": Robot, "code": Code, "fresh": Fresh}, Token: "tok-sentinel-r8o", Steps: steps(),
		Probes: []h.Probe{hooks.ArgProbe("J2: a default for where the pages start", "logs", "offset", "Paging.Offset", func(a *commandspec.Arg) { a.Default = 2 })},
	}, &h.Scenario{
		Name: "round8-obs-every", App: "obs", List: lists[1], Resolve: Resolve, OutSecrets: map[string]string{"scope": Scope}, Token: "tok-sentinel-r8o",
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return every.Mount(root, every.Code{}, o)
		},
		Steps: []h.Step{h.Ln("ok: --yes on every command", "").Exits(0).Each(
			h.V("telescope list --site-id a -y --jq length").Prints("2\n"), h.V("api graphql --query '{ me { id } }' -y").Prints(`{"me":{"id":"p1"}}`+"\n"))},
	})
}

func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	root.PersistentFlags().String("host", "", "API address")
	root.PersistentFlags().String("dome", "", "dome name")
	return cmdlist.Mount(root, code(r), o)
}

func code(r *h.Run) cmdlist.Code {
	// The site is the app's own setting, or the one the key is for.
	site := func(c *commands.Ctx) (commands.ID, error) {
		if v := r.Env("SITE"); v != "" {
			return commands.ID(v), nil
		}
		found, err := commands.Lookup(c, cmdlist.CurrentSiteOp, cmdlist.CurrentSiteVars{})
		if err != nil {
			return "", err
		}
		return found.CurrentSite.ID, nil
	}
	return cmdlist.Code{
		SiteID: site,
		DomeID: func(c *commands.Ctx) (commands.ID, error) {
			name := c.RootFlag("dome")
			if name == "" {
				return "", commands.Missing("--dome")
			}
			id, err := site(c)
			if err != nil {
				return "", err
			}
			found, err := commands.Lookup(c, cmdlist.DomeByNameOp, cmdlist.DomeByNameVars{Site: id, Dome: name})
			if err != nil {
				return "", err
			}
			if found.DomeByName == nil {
				return "", commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no dome "+name)
			}
			return found.DomeByName.ID, nil
		},
		Forced:  func(a cmdlist.TargetDeleteArgs) bool { return *a.Force },
		Several: func(a cmdlist.CredentialRevokeArgs) bool { return len(a.Ids) > 1 },
		Dome: func(row cmdlist.TelescopeListRow) string {
			return fmt.Sprintf("%s (%s m)", row.Dome.Name, *row.Dome.HeightM)
		},
		Card: func(w io.Writer, rows []cmdlist.TelescopeListRow) error {
			for _, x := range rows {
				if _, err := fmt.Fprintf(w, "[%s] %s\n", x.ID, x.Name); err != nil {
					return err
				}
			}
			return nil
		},
		NightClose: func(c *commands.Ctx, _ cmdlist.NightCloseArgs, next func() error) error {
			_, _ = fmt.Fprintln(c.Stderr, "closing")
			return next()
		},
		RawCommand: func(c *commands.Ctx, _ cmdlist.RawInput) error {
			rows, err := commands.Do(c, cmdlist.CredentialListOp, cmdlist.CredentialListVars{})
			if err != nil {
				return err
			}
			return commands.Print(c, rows)
		},
		CredentialRotateCommand: func(c *commands.Ctx, in cmdlist.CredentialRotateInput) error {
			key, err := c.ReadSecret("Key:", in.KeyStdin)
			if err != nil {
				return err
			}
			if err := c.Confirm("Rotate?"); err != nil {
				return err
			}
			return commands.Print(c, struct {
				ID  string `json:"id"`
				Len int    `json:"len"`
			}{in.ID, len(key.Reveal())})
		},
		StatsCommand: func(c *commands.Ctx, in cmdlist.StatsInput) error {
			id, err := site(c)
			if err != nil {
				return err
			}
			page, err := commands.Do(c, cmdlist.TargetListOp, cmdlist.TargetListVars{})
			if err != nil {
				return err
			}
			return commands.Print(c, struct {
				Min     int         `json:"min"`
				Only    []string    `json:"only"`
				Site    commands.ID `json:"site"`
				Targets int         `json:"targets"`
			}{in.Min, in.Only, id, len(page.Edges)})
		},
	}
}
