package commandgen

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

const droppedSDL = `
type Query {
  widgets(limit: Int, cursor: String, offset: Int, page: Int): Widgets
  gadgets(first: Int, after: String): Gadgets
  parts(limit: Int, offset: Int): [Item!]
}
type Item { id: ID name: String live: Boolean }
type Widgets { items: [Item] nextCursor: String more: Boolean pages: Int meta: Meta }
type Meta { pages: Int more: Boolean next: String rows: [Item] }
type Gadgets { nodes: [Item] edges: [GadgetEdge] pageInfo: PageInfo }
type GadgetEdge { node: Item }
type PageInfo { hasNextPage: Boolean endCursor: String }`

// TestDroppedFieldsThatPagingReads drops, for each way to page, every field
// of the answer in turn: one the paging reads is asked for, with a note
// that names it, and any other is neither. Paging never fails for a filter.
func TestDroppedFieldsThatPagingReads(t *testing.T) {
	t.Parallel()
	type spec = commandspec.PagingSpec
	cursor := func(next, items string) spec {
		return spec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: next, Items: items}
	}
	for i, tc := range []struct {
		field string
		page  spec
		reads []string // the fields the paging reads
	}{
		{"widgets", cursor(".nextCursor", ".items"), []string{"Widgets.nextCursor", "Widgets.items"}},
		{"widgets", cursor(".meta.next", ".items"), []string{"Widgets.meta", "Meta.next", "Widgets.items"}},
		{"widgets", cursor(".meta.next", ".meta.rows"), []string{"Widgets.meta", "Meta.next", "Meta.rows"}},
		{"widgets", cursor(".nextCursor // .meta.next", "[.items[] | select(.live)]"), []string{"Widgets.nextCursor", "Widgets.meta", "Meta.next", "Widgets.items", "Item.live"}},
		{"widgets", spec{Style: commandspec.PagingPage, Page: "page", HasNext: ".more", Items: ".items"}, []string{"Widgets.more", "Widgets.items"}},
		{"widgets", spec{Style: commandspec.PagingPage, Page: "page", TotalPages: ".pages", Items: ".items"}, []string{"Widgets.pages", "Widgets.items"}},
		{"widgets", spec{Style: commandspec.PagingPage, Page: "page", TotalPages: ".meta.pages", Items: ".meta.rows"}, []string{"Widgets.meta", "Meta.pages", "Meta.rows"}},
		{"widgets", spec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"}, []string{"Widgets.items"}},
		{"gadgets", spec{Style: commandspec.PagingRelay}, []string{"Gadgets.nodes", "Gadgets.pageInfo", "PageInfo.hasNextPage", "PageInfo.endCursor"}},
		{"gadgets", spec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Next: ".pageInfo.endCursor", HasNext: ".pageInfo.hasNextPage", Items: "[.edges[].node]"}, []string{"Gadgets.edges", "GadgetEdge.node", "Gadgets.pageInfo", "PageInfo.hasNextPage", "PageInfo.endCursor"}},
		{"parts", spec{Style: commandspec.PagingOffset}, nil},
		{"parts", spec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "[.[] | select(.live)]"}, []string{"Item.live"}},
	} {
		t.Run(fmt.Sprint(i, tc.field, tc.page.Style), func(t *testing.T) {
			t.Parallel()
			for _, dropped := range []string{
				"Widgets.items", "Widgets.nextCursor", "Widgets.more", "Widgets.pages", "Widgets.meta",
				"Meta.pages", "Meta.more", "Meta.next", "Meta.rows", "Item.live", "Item.name",
				"Gadgets.nodes", "Gadgets.edges", "Gadgets.pageInfo", "GadgetEdge.node", "PageInfo.hasNextPage", "PageInfo.endCursor",
			} {
				res, err := gen(t, droppedSDL,
					FilterFields(func(d *ast.Definition, f *ast.FieldDefinition) bool { return d.Name+"."+f.Name != dropped }),
					Hook(named), Hook(func(m *Model) error { return m.Page(m.Field(tc.field), tc.page) }))
				if err != nil {
					t.Errorf("%s %+v without %s: %v", tc.field, tc.page, dropped, err)
					continue
				}
				c := res.Model.Field(tc.field)
				read := slices.Contains(tc.reads, dropped)
				asked := asksForField(res.Model.g.docs[c.Document], dropped)
				if asked != read {
					t.Errorf("%s %+v without %s: asked for %v, want %v: %s", tc.field, tc.page, dropped, asked, read, c.Document)
				}
				noted := slices.ContainsFunc(res.Summary.Notes, func(n string) bool {
					return strings.HasPrefix(n, "command "+c.Name+": FilterFields drops "+dropped+",")
				})
				if noted != read {
					t.Errorf("%s %+v without %s: noted %v, want %v: %q", tc.field, tc.page, dropped, noted, read, res.Summary.Notes)
				}
				if !strings.Contains(c.Document, c.SelectionText()) {
					t.Errorf("%s %+v without %s: --select has no place in %s", tc.field, tc.page, dropped, c.Document)
				}
			}
		})
	}
}

// asksForField is whether a document asks for Type.field anywhere.
func asksForField(q *ast.QueryDocument, field string) bool {
	var in func(set ast.SelectionSet) bool
	in = func(set ast.SelectionSet) bool {
		return slices.ContainsFunc(set, func(s ast.Selection) bool {
			f, ok := s.(*ast.Field)
			return ok && (f.ObjectDefinition.Name+"."+f.Name == field || in(f.SelectionSet))
		})
	}
	return in(q.Operations[0].SelectionSet)
}
