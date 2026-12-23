package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAFilledSecretKeepsItsStdin (blind test 8, J14, J63): a secret that a
// value fills by Fill, FillAll or a Source set by hand × Secret set before or
// after × an argument of its own or a field of an input object, needed or not
// × the app answering or not. --<argument>-stdin gives it for one run, the
// plain flag does not exist, and an argument that is no secret keeps none.
func TestAFilledSecretKeepsItsStdin(t *testing.T) {
	t.Parallel()
	fill := map[string]func(m *commandgen.Model, c *commandspec.Command, name string) error{
		"Fill":    func(m *commandgen.Model, c *commandspec.Command, name string) error { return m.Fill(c, name, "pw") },
		"FillAll": func(m *commandgen.Model, _ *commandspec.Command, name string) error { return m.FillAll(name, "pw") },
		"Source": func(m *commandgen.Model, c *commandspec.Command, name string) error {
			m.Values = map[string]*commandspec.Value{"pw": {Flag: commandspec.Ptr("")}}
			c.Arg(name).Source = &commandspec.ArgSource{Value: "pw"}
			return nil
		},
	}
	for way, by := range fill {
		for _, first := range []string{"Secret first", "Secret last", "no secret"} {
			for field, name := range map[string]string{"needed": "pin", "may": "pin", "inNeeded": "in.pin", "inMay": "in.pin"} {
				list := genListWith(t, `input Needed { label: String! pin: String! } input May { label: String! pin: String }
type Query { a: Int }
type Mutation { needed(label: String!, pin: String!): Int may(label: String!, pin: String): Int inNeeded(in: Needed!): Int inMay(in: May): Int }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					c := m.Field(field)
					a := c.Arg(name)
					a.Secret = first == "Secret first"
					if err := do(by(m, c, name), m.Rename(field, "signin")); err != nil {
						return err
					}
					a.Secret = first != "no secret"
					return nil
				}))
				at := way + ", " + first + ", " + field
				for _, app := range []string{"", "from-app"} {
					e := newEnv(t, list)
					e.fake.on(field, "1")
					if app != "" {
						e.appValues["pw"] = app
					}
					r := e.run("s3cr\n", "signin", "--label", "u", "--pin-stdin")
					if first == "no secret" {
						if r.code != commandspec.ExitUsage {
							t.Errorf("%s: --pin-stdin of a plain argument: exit %d", at, r.code)
						}
						continue
					}
					if r.code != 0 || len(e.fake.requests()) != 1 || !strings.Contains(sentJSON(e.fake.requests()[0].Variables), `"pin":"s3cr"`) {
						t.Errorf("%s, app says %q: exit %d %s", at, app, r.code, r.stderr)
					}
					if r := e.run("", "signin", "--label", "u", "--pin", "s3cr"); r.code != commandspec.ExitUsage {
						t.Errorf("%s: a secret in argv: exit %d", at, r.code)
					}
					if r := e.run("", "signin", "--help"); !strings.Contains(r.stdout, "--pin-stdin") || strings.Contains(r.stdout, "--pin ") {
						t.Errorf("%s: help is\n%s", at, r.stdout)
					}
				}
			}
		}
	}
}
