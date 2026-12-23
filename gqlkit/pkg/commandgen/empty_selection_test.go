package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// TestNothingToSelect: an answer type none of whose fields can be asked
// for by default gets a command that asks for its __typename, whatever
// the reason and wherever the type stands; the other operations keep
// theirs. One such operation failed the whole generation.
func TestNothingToSelect(t *testing.T) {
	t.Parallel()
	const answers = `type User { id: ID! } type C { nodes: [E!]! pageInfo: P! } type P { hasNextPage: Boolean! endCursor: String } type Pay { e: E } `
	why := map[string]string{
		"needs an argument": `type E { user(id: ID!): User }`,
		"holds itself":      `type E { e: E }`,
		"too deep":          `type E { a: F } type F { b: G } type G { c: H } type H { d: J } type J { id: ID! }`,
		"deprecated":        `type E { id: ID! @deprecated }`,
		"filtered":          `type E { hidden: ID! }`,
		"interface":         `interface E { user(id: ID!): User } type X implements E { user(id: ID!): User }`,
		"union":             `union E = X type X { user(id: ID!): User }`,
	}
	where := map[string]string{
		"query":      `type Query { ok: User it: E }`,
		"list":       `type Query { ok: User it: [E!]! }`,
		"connection": `type Query { ok: User it(first: Int, after: String): C! }`,
		"mutation":   `type Query { ok: User } type Mutation { it: E }`,
		"payload":    `type Query { ok: User } type Mutation { it: Pay }`,
	}
	noHidden := FilterFields(func(_ *ast.Definition, f *ast.FieldDefinition) bool { return f.Name != "hidden" })
	for reason, typ := range why {
		for place, root := range where {
			t.Run(reason+"/"+place, func(t *testing.T) {
				t.Parallel()
				res, err := genWith(t, answers+typ+" "+root, Config{}, Hook(named), noHidden)
				if err != nil {
					t.Fatal(err)
				}
				if ok := res.Model.Field("ok"); ok == nil || ok.SelectPlaceholder != "id" {
					t.Errorf("the other operation's command: %+v", ok)
				}
				c := res.Model.Field("it")
				if place == "connection" && !strings.Contains(c.Document, "nodes") {
					// The connection itself has fields: pageInfo's.
					res, err := genWith(t, answers+typ+" "+root, Config{}, Hook(named), noHidden, Hook(func(m *Model) error {
						return m.Page(m.Field("it"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
					}))
					if err != nil || !strings.Contains(res.Model.Field("it").Document, "nodes { __typename }") {
						t.Errorf("paged: %v: %s", err, res.Model.Field("it").Document)
					}
					return
				}
				if c == nil || !strings.Contains(c.Document, typenameField) {
					t.Fatalf("command = %+v, want one that asks for __typename", c)
				}
				noted := slices.ContainsFunc(res.Summary.Notes, func(n string) bool {
					return strings.Contains(n, "asks only for __typename") && strings.Contains(n, "m.Select")
				})
				if want := reason != "interface" && reason != "union"; noted != want {
					t.Errorf("noted %v, want %v: %q (%s)", noted, want, res.Summary.Notes, c.Document)
				}
				// The way out the note names ends it.
				if !noted {
					return
				}
				res, err = genWith(t, answers+typ+" "+root, Config{}, Hook(named), Hook(func(m *Model) error { return m.Select(m.Field("it"), "__typename") }))
				if err != nil {
					t.Fatal(err)
				}
				for _, n := range res.Summary.Notes {
					if strings.Contains(n, "asks only") {
						t.Errorf("noted after m.Select: %s", n)
					}
				}
			})
		}
	}
}
