package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// P17: what an answer lacks because the API marks it deprecated is told.
// Not told: one FilterFields drops, one that needs an argument, an object that
// is too deep or above, and what stands around the items.
func TestDeprecatedFieldsAreTold(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { me: User! mine: User! users: Users! }
type User { id: ID! email: String @deprecated(reason: "use contact") contact: Contact }
type Contact { mail: String fax: String @deprecated }
type Users { rows: [User!]! total: Int @deprecated }`
	m, err := front(t, sdl, Config{}, Hook(named), Hook(func(m *Model) error { return m.Select(m.Field("mine"), "id") }))
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(m.g.makeSummary().Notes, "\n")
	for _, want := range []string{"User.email is deprecated, so the answer leaves it out (m.Select can name it): me, users", "Contact.fax is deprecated, so the answer leaves it out (m.Select can name it): me, users", "Users.total is deprecated"} {
		if !strings.Contains(notes, want) {
			t.Errorf("nothing says %q in\n%s", want, notes)
		}
	}
	if strings.Contains(notes, "mine") {
		t.Errorf("a selection of the hook's own is noted:\n%s", notes)
	}
}

func TestDeprecatedFieldsNobodyMisses(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { one: Node hits: [Hit!]! list(first: Int, after: String): Conn! }
type Node { id: ID! up: Node @deprecated gone: Int @deprecated sized(w: Int!): Int @deprecated a: A }
type A { x: Int b: B } type B { y: Int c: C @deprecated old: Int @deprecated } type C { z: Int }
type Person { id: ID! nick: String @deprecated } type Place { id: ID! } union Hit = Person | Place
type Conn { edges: [Edge!]! pageInfo: PageInfo! } type Edge { cursor: String @deprecated node: Node! }
type PageInfo { hasNextPage: Boolean! endCursor: String }`
	m, err := front(t, sdl, Config{}, Hook(named), FilterFields(func(_ *ast.Definition, f *ast.FieldDefinition) bool { return f.Name != "gone" }), Hook(func(m *Model) error {
		return m.Page(m.Field("list"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"})
	}))
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, n := range m.g.makeSummary().Notes {
		if strings.Contains(n, "deprecated") {
			notes = append(notes, strings.Replace(n, " is deprecated, so the answer leaves it out (m.Select can name it)", "", 1))
		}
	}
	want := []string{"B.old: list, one", "Person.nick: hits"}
	if !slices.Equal(notes, want) {
		t.Errorf("got %q", notes)
	}
}
