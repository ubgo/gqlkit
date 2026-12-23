package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const jqTableSDL = `
type User { id: ID! name: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type UserEdge { node: User! cursor: String! }
type UserConn { edges: [UserEdge!]! pageInfo: PageInfo! }
type Query { users: [User!]! user(id: ID!): User userPage(first: Int, after: String): UserConn! }
type Mutation { relabel(ids: [ID!]!): [User!]! }
`

// jqTableList is the app: generated lists with the generator's default
// columns, one with a hook's columns (users), a table format with
// columns of its own (wide), and custom commands printing c.Call's
// *Result and a raw value.
func jqTableList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, jqTableSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = map[string]*commandspec.Format{
			"wide": {Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "WHO", Path: ".name"}, {Title: "KEY", Path: ".id"}}},
		}
		m.Field("users").Output.Columns = []commandspec.Column{{Title: "USER", Path: ".id"}, {Title: "LABEL", Path: ".name"}}
		for _, name := range []string{"call-users", "raw-users"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Print users", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		return m.Page(m.Field("userPage"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
	}))
}

// TestTableJQResultsOneRule (class guard, D13 of blind test 3): under -o
// table, a --jq result that is a plain value (a scalar, a list of plain
// values) prints alone, one per line with no title row, whatever made
// the table's columns; objects and lists of objects go through the
// columns. Every command kind (a generated list, a get, a mutation, a
// paged --all, c.Print of a *Result and of a raw value, api graphql) ×
// columns made by the generator, a hook, a table format, the runner
// (--select, api graphql) × a scalar, a list of scalars, an object and a
// list of objects. A scalar was exit 12 where a hook or the generator
// made the columns and exit 0 where the runner did.
func TestTableJQResultsOneRule(t *testing.T) {
	t.Parallel()
	list := jqTableList(t)
	users := `[{"id":"u1","name":"Ann"},{"id":"u2","name":"Bob"}]`
	type kind struct {
		args []string
		one  bool // the answer is one object, not a list
	}
	kinds := map[string]kind{
		"list (hook columns)":          {args: []string{"users"}},
		"get":                          {args: []string{"user", "--id", "u1"}, one: true},
		"mutation (generator columns)": {args: []string{"relabel", "--ids", "u1,u2"}},
		"paged --all":                  {args: []string{"user-page", "--all"}},
		"c.Print of a Result":          {args: []string{"call-users"}},
		"c.Print of a value":           {args: []string{"raw-users"}},
		"api graphql":                  {args: []string{"api", "graphql", "--query", "{ users { id name } }"}},
	}
	formats := map[string][]string{
		"command's columns": {"-o", "table"},
		"format's columns":  {"-o", "wide"},
		"runner's columns":  {"-o", "table", "--select", "id name"},
	}
	for kname, k := range kinds {
		for fname, f := range formats {
			if fname == "runner's columns" && (kname == "api graphql" || strings.HasPrefix(kname, "c.Print")) {
				continue // no --select on api graphql or a custom command
			}
			results := map[string]string{"scalar": ".[0].id", "list of scalars": "map(.id)", "object": ".[0]", "list of objects": "."}
			if k.one {
				results = map[string]string{"scalar": ".id", "list of scalars": "[.id]", "object": ".", "list of objects": "[.]"}
			}
			if kname == "api graphql" {
				for r, jq := range results {
					results[r] = ".users | " + jq
				}
			}
			for rname, jq := range results {
				e := newEnv(t, list)
				e.fake.on("users", users)
				e.fake.on("relabel", users)
				e.fake.on("user", `{"id":"u1","name":"Ann"}`)
				e.fake.on("userPage", `{"edges":[{"node":{"id":"u1","name":"Ann"},"cursor":"c1"},{"node":{"id":"u2","name":"Bob"},"cursor":"c2"}],"pageInfo":{"hasNextPage":false,"endCursor":"c2"}}`)
				e.setup = func(a *App) {
					a.Handle("call-users", func(c *Ctx) error {
						r, err := c.Call("users", nil)
						if err != nil {
							return err
						}
						return c.Print(r)
					})
					a.Handle("raw-users", func(c *Ctx) error { return c.Print(json.RawMessage(users)) })
				}
				args := append(slices.Clone(k.args), f...)
				args = append(args, "--jq", jq)
				r := e.run("", args...)
				label := fmt.Sprintf("%s, %s, %s %q", kname, fname, rname, args)
				if r.code != 0 {
					t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
					continue
				}
				lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
				switch rname {
				case "scalar":
					if r.stdout != "u1\n" {
						t.Errorf("%s: printed %q, want the value alone", label, r.stdout)
					}
				case "list of scalars":
					want := []string{"u1", "u2"}
					if k.one {
						want = want[:1]
					}
					if !slices.Equal(lines, want) {
						t.Errorf("%s: printed %q, want one value per line", label, r.stdout)
					}
				default:
					if len(lines) < 2 || !strings.Contains(r.stdout, "u1") || !strings.Contains(r.stdout, "Ann") {
						t.Errorf("%s: printed %q, want a title row and the rows", label, r.stdout)
					}
				}
			}
		}
	}
}
