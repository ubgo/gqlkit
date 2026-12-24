package orbit_test

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit"
	noFlags "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit/cmdlist_secret"
	withFlags "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit/cmdlist_valued"
	everyKind "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit/cmdlist_variants"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// valued are orbit2: with a flag beside each fill, with a secret nobody can
// give on the command line, and with every kind of argument filled.
func valued() []*h.Scenario {
	lists := orbit.Lists()
	// These lists name fewer secret fields than orbit's.
	hidden := Secrets()
	for _, n := range []string{"pin", "ratio", "META", "CODE1", "CODE2", "MATRIX", "REC1", "REC2"} {
		delete(hidden, n)
	}
	part := func(name string, list h.List, mount h.Mount, steps []h.Step, probes ...h.Probe) *h.Scenario {
		return &h.Scenario{
			Name: "round5-orbit2" + name, App: "orbit2", List: list, Mount: failing(mount), Resolve: Resolve, Bend: Bend,
			InSecrets: map[string]string{"given": "PWIN1", "argvkey": "ARGVKEY1"}, OutSecrets: hidden, Token: "tok-APPAUTH-77", Steps: steps, Probes: probes,
		}
	}
	refused := func(field, arg string, change func(m *commandgen.Model, a *commandspec.Arg) error) h.Probe {
		return hooks.Probe("F1, F7: a secret argument the app fills: "+field, "Secret", func(m *commandgen.Model) error {
			a := m.Field(field).Arg(arg)
			a.Secret = true
			return change(m, a)
		})
	}
	plain := func(*commandgen.Model, *commandspec.Arg) error { return nil }
	return []*h.Scenario{
		part("", lists[1], func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			return withFlags.Mount(root, withFlags.Code{DeployKey: func(c *commands.Ctx) (string, error) {
				p, err := commands.Lookup(c, withFlags.AtlasKeyOp, withFlags.AtlasKeyVars{})
				if err != nil {
					return "", err
				}
				return p.Project.DeployKey.Reveal(), nil
			}, Pin: func(c *commands.Ctx) (string, error) {
				m, err := commands.Lookup(c, withFlags.MasterOp, withFlags.MasterVars{})
				return m.MasterKey.Reveal(), err
			}}, o)
		}, valuedSteps(), refused("deploysWithKey", "deployKey", plain), refused("checkPin", "pin", plain)),
		part("-secret", lists[2], func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			return noFlags.Mount(root, noFlags.Code{DeployKey: func(c *commands.Ctx) (string, error) {
				if key := r.Env("KEY"); key != "" {
					return c.MarkSecret(key).Reveal(), nil
				}
				p, err := commands.Lookup(c, noFlags.AtlasKeyOp, noFlags.AtlasKeyVars{})
				if err != nil {
					return "", err
				}
				return p.Project.DeployKey.Reveal(), nil
			}, Pin: func(*commands.Ctx) (string, error) { return "", commands.ErrNotSet }}, o)
		}, secretSteps()),
		part("-variants", lists[3], func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return everyKind.Mount(root, everyKind.Code{
				DeployKey: func(*commands.Ctx) (string, error) { return "", commands.ErrNotSet },
				Payload: func(c *commands.Ctx) (json.RawMessage, error) {
					m, err := commands.Lookup(c, everyKind.MasterOp, everyKind.MasterVars{})
					if err != nil {
						return nil, err
					}
					return json.Marshal(m.MasterKey.Reveal())
				},
				Who: func(*commands.Ctx) (string, error) { return "VALUE-DEFAULT", nil },
			}, o)
		}, variantSteps(), refused("login", "pin", plain), refused("checkPin", "pin", func(_ *commandgen.Model, a *commandspec.Arg) error {
			a.Default = "HOOK-DEFAULT"
			return nil
		})),
	}
}

// failing gives a run a sender that fails with what it was given.
func failing(mount h.Mount) h.Mount {
	return func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
		send := o.Send
		o.Send = func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
			if r.Env("SENDERR") == "1" {
				return nil, fmt.Errorf("sender: %s", req.Variables)
			}
			return send(ctx, cmd, req)
		}
		return mount(root, o, r)
	}
}

// valuedSteps are the lines over the mask, and what the app looks up.
func valuedSteps() []h.Step {
	return []h.Step{
		h.Ln("ok: its own mask, no unwrap", "master-key").Exits(0).Prints(`"***"` + "\n"),
		h.Ln("ok: in a table", "project --slug a -o table").Exits(0),
		h.Ln("ok: --reveal", "master-key --reveal").Reveal().Exits(0).Prints(`"«MASTER»"` + "\n"),
		h.Ln("ok: the mask mode over --reveal", "master-key --reveal").With("AGENT").Exits(0).Prints(`"***"` + "\n"),
		h.Ln("ok: in yaml", "master-key --reveal -o yaml").With("AGENT").Exits(0).Prints("\"***\"\n"),
		h.Ln("ok: api graphql", "api graphql --query '{masterKey}'").Exits(0).Prints(`{"masterKey":"***"}` + "\n"),
		h.Ln("ok: the fallback's lookup", "deploys-with-key").Exits(0).Sends("", `"deployKey":"«PROJKEY»"`),
		h.Ln("ok: a plain argument's flag wins over its lookup", "check-pin --pin PWARG1").Exits(0).Sends(`"pin":"PWARG1"`),
		h.Ln("ok: a plain argument's value on argv", "deploys-with-key --project-key KEYARG1 --dry-run").Exits(0).Sends(),
		h.Ln("ok: a looked-up argument, a dry run", "check-pin --dry-run").Exits(0).Sends().Shows("$lookup:pin"),
		h.Ln("ok: a looked-up argument in a sender's error", "check-pin").With("SENDERR").Exits(8),
		h.Ln("ok: its help", "check-pin --help").Exits(0),
	}
}

// secretSteps are the lines over a secret no flag takes.
func secretSteps() []h.Step {
	return []h.Step{
		h.Ln("F7: a value's flag does not take a secret on argv", "deploys-with-key --project-key «argvkey»").Exits(2).Sends(),
		h.Ln("F7: with =", "deploys-with-key --project-key=«argvkey»").Exits(2).Sends(),
		h.Ln("F7: with a dry run", "deploys-with-key --project-key «argvkey» --dry-run").Exits(2).Sends(),
		h.Ln("ok: the fallback's value in a dry run", "deploys-with-key --dry-run").Exits(0),
		h.Ln("ok: the app's value in a dry run", "deploys-with-key --dry-run").Env("KEY", "«given»").Exits(0).Sends(),
		h.Ln("ok: the fallback's value echoed by the server", "deploys-with-key").Mode("echo-vars").Exits(1),
	}
}

// variantSteps are the lines over a flag beside each kind of filled argument.
func variantSteps() []h.Step {
	return []h.Step{
		h.Ln("F1: a given field wins over it", `create-connection --name FLAGNAME --url u --input-json '{"auth":{"user":"u","pin":"p"}}'`).Exits(0).Sends(`"name":"FLAGNAME"`),
		h.Ln("F1: and one in the object's JSON", "create-connection --input-json -").Input(`{"name":"JSONNAME","url":"u","auth":{"user":"u","pin":"p"}}`).Exits(0).Sends(`"name":"JSONNAME"`),
		h.Ln("F1: a given JSON wins over a lookup", "import-credentials --payload -").Input(`{"mine":1}`).Exits(0).Sends(`"payload":{"mine":1}`),
		h.Ln("F1: a dry run", "import-credentials --payload - --dry-run").Input(`{"mine":1}`).Exits(0).Sends().Never("masterKey }"),
		h.Ln("F1: a given file wins over a value's default", "set-pin --slug a --pin «tmp»/pin.txt --select id").File("pin.txt", "FILEPIN").Exits(0).Sends(`"pin":"FILEPIN"`),
		h.Ln("F1: a file from stdin", "set-pin --slug a --pin - --select id").Input("STDINPIN").Exits(0).Sends(`"pin":"STDINPIN"`),
		h.Ln("ok: nothing given, the value's default", "login --email a").Exits(0).Sends(`"pin":"VALUE-DEFAULT"`),
		h.Ln("ok: nothing given, the hook's default", "check-pin").Exits(0).Sends(`"pin":"HOOK-DEFAULT"`),
		h.Ln("ok: a given one over the hook's default", "check-pin --pin P2").Exits(0).Sends(`"pin":"P2"`),
		h.Ln("ok: its help", "login --help").Exits(0),
	}
}
