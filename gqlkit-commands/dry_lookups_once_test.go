package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAHandlersDryRunListsEachLookupOnce (class guard, I64 of blind test 7):
// a handler that makes three requests in every order, each needing none, one
// or two lookups: in a dry run each lookup shows with the request that needs
// it first and nowhere else, as a real run sends it once. Before, every
// later request listed all of the earlier lookups again.
func TestAHandlersDryRunListsEachLookupOnce(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Query { user(teamId: ID!): String site(shopId: ID!): String both(teamId: ID!, shopId: ID!): String team: String shop: String }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Arguments = map[string]*commandspec.ListBinding{}
		for key, query := range map[string]string{"teamId": "team", "shopId": "shop"} {
			m.Arguments[key] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "query { " + query + " }", Pick: "." + query}}
			for _, c := range m.Commands {
				if a := c.Arg(key); a != nil {
					a.Source = &commandspec.ArgSource{Resolve: key}
				}
			}
		}
		m.Add(runCommand(nil))
		return nil
	}))
	calls := map[string][]string{"user": {"teamId"}, "site": {"shopId"}, "both": {"teamId", "shopId"}, "query": nil}
	names := map[string]string{}
	for _, c := range decodeList(t, list).Commands {
		names[c.Field] = c.Name
	}
	for a := range calls {
		for b := range calls {
			for c := range calls {
				order := []string{a, b, c}
				e := newEnv(t, list)
				e.setup = func(app *App) {
					app.Handle("run", func(c *Ctx) error {
						for _, name := range order {
							var err error
							if name == "query" {
								err = c.Query("query { team }", nil, nil)
							} else {
								_, err = c.Call(names[name], nil)
							}
							if err != nil {
								return err
							}
						}
						return nil
					})
				}
				r := e.run("", "run", "--dry-run")
				lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
				if r.code != 0 || len(lines) != len(order) {
					t.Fatalf("%v: exit %d %q %s", order, r.code, r.stdout, r.stderr)
				}
				seen := map[string]bool{}
				for i, line := range lines {
					var got struct{ Lookups []struct{ Resolve string } }
					if err := json.Unmarshal([]byte(line), &got); err != nil {
						t.Fatal(err)
					}
					var want, have []string
					for _, key := range calls[order[i]] {
						if !seen[key] {
							want = append(want, key)
						}
						seen[key] = true
					}
					for _, l := range got.Lookups {
						have = append(have, l.Resolve)
					}
					if strings.Join(have, " ") != strings.Join(want, " ") {
						t.Errorf("%v: request %d lists the lookups %q, want %q", order, i+1, have, want)
					}
				}
			}
		}
	}
}
