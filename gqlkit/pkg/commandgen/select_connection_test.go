package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestSelectOnAConnection (blind test 8, J56): Model.Select sets one item's
// selection of a connection whether the hook pages it before, after or
// never; a selection of the connection's own fields stays the whole
// answer's. It walks the shapes a connection has. The selections of
// connections before it were all of paged ones, or of the whole answer.
func TestSelectOnAConnection(t *testing.T) {
	t.Parallel()
	const pageInfo = "pageInfo { hasNextPage endCursor }"
	page := func(m *Model) error {
		return m.Page(m.Field("conn"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
	}
	for _, s := range []struct{ name, fields, items string }{
		{"nodes", "nodes: [Item!]!", "nodes { %s }"},
		{"edges", "edges: [Edge!]!", "edges { node { %s } }"},
		{"nullable edges", "edges: [Edge]", "edges { node { %s } }"},
		{"nodes and edges", "nodes: [Item!]! edges: [Edge!]!", "nodes { %s }"},
		{"a total", "totalCount: Int! nodes: [Item!]!", "nodes { %s }"},
		{"an id of its own", "id: ID! nodes: [Item!]!", "nodes { %s }"},
	} {
		for _, sel := range []struct{ name, text string }{
			{"an item's", "id"}, {"an item's object", "id owner { name }"}, {"an item's alias", "key: id"},
			{"the whole answer's", fmt.Sprintf(s.items, "id")}, {"the default again", ""}, {"the page's own field", "pageInfo { endCursor }"},
		} {
			for _, paged := range []string{"never", "before", "after", "and off again"} {
				t.Run(s.name+"/"+sel.name+"/paged "+paged, func(t *testing.T) {
					t.Parallel()
					whole := strings.Contains(sel.text, "nodes") || strings.Contains(sel.text, "edges") || strings.Contains(sel.text, "pageInfo")
					if whole && (paged == "before" || paged == "after") {
						t.Skip("a paged connection's selection is one item's")
					}
					sdl := "type Owner { name: String } type Item { id: ID! title: String owner: Owner }\n" +
						"type Edge { node: Item cursor: String } type PageInfo { hasNextPage: Boolean! endCursor: String }\n" +
						"type ItemConn { " + s.fields + " pageInfo: PageInfo! }\ntype Query { conn(first: Int, after: String): ItemConn! }"
					res, err := gen(t, sdl, Hook(func(m *Model) error {
						steps := []func(*Model) error{func(m *Model) error { return m.Select(m.Field("conn"), sel.text) }}
						switch paged {
						case "before":
							steps = append([]func(*Model) error{page}, steps...)
						case "after":
							steps = append(steps, page)
						case "and off again":
							steps = append(steps, func(m *Model) error { return m.Page(m.Field("conn"), commandspec.PagingSpec{}) })
						}
						for _, step := range steps {
							if err := step(m); err != nil {
								return err
							}
						}
						return nil
					}))
					if err != nil {
						t.Fatal(err)
					}
					c := res.Model.Field("conn")
					_, doc, _ := strings.Cut(c.Document, ") { conn")
					switch {
					case sel.text == "":
						if !strings.Contains(doc, "id title") {
							t.Errorf("not the default selection: %s", doc)
						}
					case whole:
						if !strings.HasSuffix(doc, " { "+sel.text+" } }") {
							t.Errorf("not the hook's own selection: %s", doc)
						}
					default:
						for _, want := range []string{fmt.Sprintf(s.items[:strings.Index(s.items, "%s")+2], sel.text), pageInfo} {
							if !strings.Contains(doc, want) {
								t.Errorf("no %q in %s", want, doc)
							}
						}
						if strings.Contains(s.fields, "totalCount") != strings.Contains(doc, "totalCount") {
							t.Errorf("the connection's own fields are gone: %s", doc)
						}
						if c.SelectPlaceholder != sel.text {
							t.Errorf("--select replaces %q, want %q", c.SelectPlaceholder, sel.text)
						}
					}
				})
			}
		}
	}
}
