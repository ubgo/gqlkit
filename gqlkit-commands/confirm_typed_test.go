package commands

import (
	"fmt"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I37 and I17: `--env prod --confirm prod` was "does not
// match" (the enum's value is PROD), and an argument left at its schema
// default "has none" to type back, also with --confirm. What is typed back
// is read as the argument's own flag is, and is compared with the value the
// server acts on: every kind Match takes, given in every form or left to
// every kind of default, answered by --confirm and on a terminal, in every
// mode.
func TestConfirmTypedBackIsReadAsTheFlag(t *testing.T) {
	t.Parallel()
	const sdl = `scalar BigInt enum Env { DEV PROD } enum Level { low LOW }
input In { env: Env = PROD name: String deep: In }
type Query { a: Int }
type Mutation { env(v: Env!): Boolean level(v: Level!): Boolean int(v: Int!): Boolean big(v: BigInt!): Boolean text(v: String!): Boolean id(v: ID!): Boolean
denv(v: Env = PROD): Boolean dint(v: Int = 7): Boolean dtext(v: String = "PROD"): Boolean did(v: ID = 7): Boolean hooked(v: Env): Boolean doc(v: Env = DEV): Boolean
field(v: In): Boolean none(v: Env): Boolean blank(v: String = ""): Boolean }`
	const big = "99999999999999999999"
	for _, tc := range []struct {
		command  string
		args     []string
		yes, not []string // typed back: that value, another one
	}{
		{"env", []string{"--v=prod"}, []string{"prod", "PROD", "Prod"}, []string{"dev", "DEV", "x", "", "PROD DEV"}},
		{"env", []string{"--v=PROD"}, []string{"prod", "PROD"}, []string{"DEV"}},
		{"level", []string{"--v=LOW"}, []string{"LOW"}, []string{"low", "Low"}},
		{"int", []string{"--v=007"}, []string{"007", "7", "+7"}, []string{"8", "0x7", "7.0", ""}},
		{"big", []string{"--v=" + big}, []string{big, "+" + big}, []string{big + "0", "9"}},
		{"text", []string{"--v=prod"}, []string{"prod"}, []string{"PROD", "Prod"}},
		{"id", []string{"--v=007"}, []string{"007"}, []string{"7"}},
		{"denv", nil, []string{"PROD", "prod"}, []string{"DEV"}},
		{"dint", nil, []string{"7", "07"}, []string{"8"}},
		{"dtext", nil, []string{"PROD"}, []string{"prod"}},
		{"did", nil, []string{"7"}, []string{"8"}},
		{"hooked", nil, []string{"PROD", "prod"}, []string{"DEV"}},
		{"doc", nil, []string{"PROD", "prod"}, []string{"DEV"}},
		{"field", []string{"--name=n"}, []string{"PROD", "prod"}, []string{"DEV"}},
		{"field", []string{"--env=dev"}, []string{"dev", "DEV"}, []string{"PROD"}},
	} {
		for _, mode := range []string{"", commandspec.ModeReplace, commandspec.ModeWrap} {
			e := typedBackEnv(t, sdl, mode, tc.command)
			for want, words := range map[int][]string{commandspec.ExitOK: tc.yes, commandspec.ExitConfirmationRequired: tc.not} {
				for _, word := range words {
					at := fmt.Sprintf("%s %q, mode %q, typed back %q", tc.command, tc.args, mode, word)
					run := func(how, stdin string, args ...string) {
						before := len(e.fake.requests())
						r := e.run(stdin, append(append([]string{tc.command}, tc.args...), args...)...)
						if sent := len(e.fake.requests()) - before; r.code != want || sent != map[bool]int{true: 1}[want == 0] {
							t.Errorf("%s, %s: exit %d, %d sent; want exit %d: %s", at, how, r.code, sent, want, r.stderr)
						}
					}
					e.tty = [3]bool{}
					run("--confirm", "", "--confirm="+word)
					e.tty = [3]bool{true, true, true}
					run("on a terminal", word+"\n")
				}
			}
			e.tty = [3]bool{}
			if r := e.run("", append([]string{tc.command}, tc.args...)...); r.code != commandspec.ExitConfirmationRequired {
				t.Errorf("%s %q, mode %q, not confirmed: exit %d %s", tc.command, tc.args, mode, r.code, r.stderr)
			}
		}
	}
	// Nothing to type back stays exit 2: no value, no default, an object
	// that is not sent, an empty default.
	for _, args := range [][]string{{"none"}, {"field"}, {"blank"}} {
		if r := typedBackEnv(t, sdl, "", args[0]).run("", append(args, "--confirm=PROD")...); r.code != commandspec.ExitUsage {
			t.Errorf("%q: exit %d %s; want exit 2", args, r.code, r.stderr)
		}
	}
}

// typedBackEnv mounts sdl with a command that asks for v (or v.env) back.
func typedBackEnv(t *testing.T, sdl, mode, command string) *env {
	t.Helper()
	e := newEnv(t, genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"BigInt": commandspec.ArgInt}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, c := range m.Commands {
			if c.Kind != commandspec.KindMutation {
				continue
			}
			c.Name = c.Field
			c.Confirm = &commandspec.Confirm{Match: "v"}
			if mode != "" {
				c.Custom = &commandspec.CustomSpec{Mode: mode}
			}
			switch c.Field {
			case "field":
				c.Confirm.Match = "v.env"
			case "hooked":
				c.Arg("v").Default = "prod"
			case "doc":
				c.Document = "mutation($v: Env = PROD) { doc(v: $v) }"
			}
		}
		return nil
	})))
	e.setup = func(a *App) {
		for _, c := range decodeList(t, e.list).Commands {
			switch {
			case c.Custom == nil:
			case mode == commandspec.ModeReplace:
				a.Handle(c.Name, func(ctx *Ctx) error { _, err := ctx.Call(c.Name, nil); return err })
			default:
				a.Wrap(c.Name, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
			}
		}
	}
	e.fake.on(command, `true`)
	return e
}
