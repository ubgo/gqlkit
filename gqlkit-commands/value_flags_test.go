package commands

import (
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAFlagAnErrorNamesIsOneTheCommandTakes (blind test 8, J13): every way a
// value fills an argument (its Source, a lookup's Uses, a variable of its
// document, of a fallback's document) × an argument the schema needs or not,
// with no Command.Values in the hook. Whoever does what the error says gets
// on, to the end; help and describe list the flags.
func TestAFlagAnErrorNamesIsOneTheCommandTakes(t *testing.T) {
	t.Parallel()
	const byTwo = "query($ws: ID!, $project: String!) { proj(ws: $ws, slug: $project) { id } }"
	ways := map[string]struct {
		source commandspec.ArgSource
		uses   []string
		via    bool // ws comes from a fallback that reads team
		flags  []string
	}{
		"a value":              {source: commandspec.ArgSource{Value: "project"}, flags: []string{"--project"}},
		"uses":                 {source: commandspec.ArgSource{Resolve: "byslug"}, uses: []string{"ws", "project"}, flags: []string{"--ws", "--project"}},
		"a document variable":  {source: commandspec.ArgSource{Resolve: "byslug"}, flags: []string{"--ws", "--project"}},
		"a fallback, by value": {source: commandspec.ArgSource{Value: "ws"}, via: true, flags: []string{"--ws", "--team"}},
		"a fallback of uses":   {source: commandspec.ArgSource{Resolve: "byslug"}, uses: []string{"ws", "project"}, via: true, flags: []string{"--ws", "--team", "--project"}},
	}
	named := regexp.MustCompile(`give it with (--[a-z]+)`)
	for name, way := range ways {
		for _, need := range []string{"!", ""} {
			list := genListWith(t, `type P { id: ID! }
type Query { proj(ws: ID!, slug: String!): P team(name: String!): P items(projectId: ID`+need+`): [P!]! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Values = map[string]*commandspec.Value{"ws": {}, "project": {}, "team": {}}
				if way.via {
					m.Values["ws"].Fallback = &commandspec.Fallback{Query: "query($team: String!) { team(name: $team) { id } }", Pick: ".team.id"}
				}
				m.Arguments = map[string]*commandspec.ListBinding{"byslug": {Resolve: &commandspec.Resolve{Uses: way.uses, Query: byTwo, Pick: ".proj.id"}}}
				a := m.Field("items").Arg("projectId")
				a.Source, a.Flag = &way.source, ""
				return m.Rename("items", "items")
			}))
			e := newEnv(t, list)
			for _, f := range []string{"proj", "team"} {
				e.fake.on(f, `{"id":"p1"}`)
			}
			e.fake.on("items", "[]")
			for _, page := range [][]string{{"items", "--help"}, {"describe", "items", "--json"}} {
				r := e.run("", page...)
				for _, f := range way.flags {
					if !strings.Contains(r.stdout, f) && !strings.Contains(r.stdout, `"flag":"`+f[2:]+`"`) {
						t.Errorf("%s, projectId: ID%s: %v does not list %s", name, need, page, f)
					}
				}
			}
			args := []string{"items"}
			for range way.flags {
				r := e.run("", args...)
				m := named.FindStringSubmatch(r.stderr)
				if r.code == 0 {
					break
				}
				if m == nil {
					t.Fatalf("%s, projectId: ID%s, %v: exit %d %s", name, need, args, r.code, r.stderr)
				}
				args = append(args, m[1], "x")
			}
			if r := e.run("", args...); r.code != 0 {
				t.Errorf("%s, projectId: ID%s, %v: exit %d %s", name, need, args, r.code, r.stderr)
			}
		}
	}
	// A custom command that reads a value it does not declare has no such
	// flag, and does not advise it.
	list := genListWith(t, `type Query { a: Int }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"ws": {}}
		m.Add(&commandspec.Command{Name: "ask", Kind: commandspec.KindCustom, Summary: "Ask", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
	e := newEnv(t, list)
	e.setup = func(a *App) {
		a.Handle("ask", func(c *Ctx) error { _, err := c.RequireValue("ws"); return err })
	}
	if r := e.run("", "ask"); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "ws is not set; give it with the app's settings") {
		t.Errorf("exit %d %s", r.code, r.stderr)
	}
}
