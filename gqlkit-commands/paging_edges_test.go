package commands

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const pagingEdgesSDL = `
type Item { id: ID! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type ItemEdge { node: Item! cursor: String! }
type RelConn { edges: [ItemEdge!]! pageInfo: PageInfo! }
type CurPage { items: [Item!]! next: String hasMore: Boolean! }
type BarePage { items: [Item!]! next: String }
type PgPage { rows: [Item!]! hasMore: Boolean! }
type TpPage { rows: [Item!]! totalPages: Int! }
type Query {
  rel(first: Int, after: String): RelConn!
  cur(limit: Int, cursor: String): CurPage!
  bare(limit: Int, cursor: String): BarePage!
  pg(page: Int, perPage: Int): PgPage!
  tp(page: Int, perPage: Int): TpPage!
  off(limit: Int, offset: Int): [Item!]!
}
`

// edgePage is one page a fake server gives: its items, whether it says
// more pages follow, its next cursor ("-" null), its total pages, and a
// field of the wrong kind (shape: "items", "more", "total").
type edgePage struct {
	items  []string
	more   bool
	cursor string
	total  int
	shape  string
}

// body is the page's answer in a paging style's shape.
func (p edgePage) body(style string) string {
	items := make([]string, len(p.items))
	for i, id := range p.items {
		items[i] = `{"id":"` + id + `"}`
	}
	list := "[" + strings.Join(items, ",") + "]"
	if p.shape == "items" {
		list = `"oops"`
	}
	more := fmt.Sprint(p.more)
	if p.shape == "more" {
		more = `"yes"`
	}
	cursor := `"` + p.cursor + `"`
	if p.cursor == "-" {
		cursor = "null"
	}
	total := fmt.Sprint(p.total)
	if p.shape == "total" {
		total = `"3"`
	}
	switch style {
	case "rel":
		edges := make([]string, len(p.items))
		for i, it := range items {
			edges[i] = `{"node":` + it + `,"cursor":"x"}`
		}
		e := "[" + strings.Join(edges, ",") + "]"
		if p.shape == "items" {
			e = `"oops"`
		}
		return `{"edges":` + e + `,"pageInfo":{"hasNextPage":` + more + `,"endCursor":` + cursor + `}}`
	case "cur":
		return `{"items":` + list + `,"next":` + cursor + `,"hasMore":` + more + `}`
	case "bare":
		return `{"items":` + list + `,"next":` + cursor + `}`
	case "pg":
		return `{"rows":` + list + `,"hasMore":` + more + `}`
	case "tp":
		return `{"rows":` + list + `,"totalPages":` + total + `}`
	}
	return list // off
}

// pagingEdge is one way a server's pages end. code is the error code the
// run ends with ("" none: exit 0); every case prints the items it read
// before but a wrong shape (exit 1), whose collected output prints
// nothing.
type pagingEdge struct {
	name   string
	styles []string
	pages  []edgePage
	code   string
	exit   int
	// printed are the items a run prints (streamed runs print what came
	// before a wrong shape too).
	printed []string
}

var pagingEdges = []pagingEdge{
	{name: "clean end", styles: []string{"rel", "cur", "bare", "pg", "tp", "off"},
		pages:   []edgePage{{items: []string{"a"}, more: true, cursor: "c1", total: 2}, {items: []string{"b"}, cursor: "-", total: 2}, {}},
		printed: []string{"a", "b"}},
	{name: "more and no cursor", styles: []string{"rel", "cur"},
		pages: []edgePage{{items: []string{"a"}, more: true, cursor: "-"}},
		code:  commandspec.CodePagingCut, exit: commandspec.ExitPartial, printed: []string{"a"}},
	{name: "more and an empty cursor", styles: []string{"rel", "cur"},
		pages: []edgePage{{items: []string{"a"}, more: true, cursor: ""}},
		code:  commandspec.CodePagingCut, exit: commandspec.ExitPartial, printed: []string{"a"}},
	{name: "more and an empty page", styles: []string{"rel", "cur", "pg", "tp"},
		pages: []edgePage{{items: []string{"a"}, more: true, cursor: "c1", total: 3}, {more: true, cursor: "c2", total: 3}},
		code:  commandspec.CodePagingCut, exit: commandspec.ExitPartial, printed: []string{"a"}},
	{name: "total pages shrink", styles: []string{"tp"},
		pages: []edgePage{{items: []string{"a"}, total: 3}, {items: []string{"b"}, total: 2}},
		code:  commandspec.CodePagingCut, exit: commandspec.ExitPartial, printed: []string{"a", "b"}},
	{name: "a cursor again", styles: []string{"rel", "cur", "bare"},
		pages: []edgePage{{items: []string{"a"}, more: true, cursor: "c1"}, {items: []string{"b"}, more: true, cursor: "c1"}},
		code:  commandspec.CodePagingLoop, exit: commandspec.ExitPartial, printed: []string{"a", "b"}},
	{name: "items not a list", styles: []string{"rel", "cur", "bare", "pg", "tp"},
		pages: []edgePage{{items: []string{"a"}, more: true, cursor: "c1", total: 2}, {shape: "items", more: true, cursor: "c2", total: 2}},
		code:  commandspec.CodeAPIError, exit: commandspec.ExitAPIError},
	{name: "more not a boolean", styles: []string{"rel", "cur", "pg"},
		pages: []edgePage{{items: []string{"a"}, more: true, cursor: "c1"}, {items: []string{"b"}, shape: "more", cursor: "c2"}},
		code:  commandspec.CodeAPIError, exit: commandspec.ExitAPIError},
	{name: "total not a number", styles: []string{"tp"},
		pages: []edgePage{{items: []string{"a"}, total: 2}, {items: []string{"b"}, shape: "total"}},
		code:  commandspec.CodeAPIError, exit: commandspec.ExitAPIError},
}

// pagingEdgesList is the app: one paged command per style, a page of one
// item, and a custom command that reads every page with c.CallAll.
func pagingEdgesList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, pagingEdgesSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 1
		every := &commandspec.Command{Name: "every", Kind: commandspec.KindCustom, Summary: "Read every page of a command"}
		every.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"command"}}
		m.Add(every)
		return errors.Join(
			m.Page(m.Field("rel"), commandspec.PagingSpec{Style: commandspec.PagingRelay}),
			m.Page(m.Field("cur"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", HasNext: ".hasMore", Items: ".items"}),
			m.Page(m.Field("bare"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"}),
			m.Page(m.Field("pg"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".hasMore", Items: ".rows"}),
			m.Page(m.Field("tp"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: ".totalPages", Items: ".rows"}),
			m.Page(m.Field("off"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		)
	}))
}

// TestEveryPagingEdgeEndsAsDocumented (class guard, D12 of blind test 3):
// every paging style against every way a server's pages end, for --all
// collected on a terminal and streamed in a pipe, and for c.CallAll. A
// server that says more pages follow but gives no cursor, an empty page,
// fewer total pages than an earlier page said, or a cursor it gave
// before, ends the run with exit 11 (paging_cut, paging_loop) after the
// items read before are printed, and Result.Partial reports it to a
// handler; a page whose items, hasNext or total pages are of the wrong
// kind is exit 1. --all ended with exit 0 and a cut list on the first
// three, printed "oops" as an item and took the string "yes" as true.
func TestEveryPagingEdgeEndsAsDocumented(t *testing.T) {
	t.Parallel()
	list := pagingEdgesList(t)
	for _, edge := range pagingEdges {
		for _, style := range edge.styles {
			for _, mode := range []string{"collected", "streamed", "callall"} {
				e := newEnv(t, list)
				var mu sync.Mutex
				n := 0
				e.fake.handlers[style] = func(gqlReq) (int, string, map[string]string) {
					mu.Lock()
					defer mu.Unlock()
					p := edgePage{cursor: "-"}
					if n < len(edge.pages) {
						p = edge.pages[n]
					}
					n++
					return 200, `{"data":{"` + style + `":` + p.body(style) + `}}`, nil
				}
				var partial error
				e.setup = func(a *App) {
					a.Handle("every", func(c *Ctx) error {
						r, err := c.CallAll(c.Args[0], nil)
						if err != nil {
							return err
						}
						partial = r.Partial()
						return c.Print(r)
					})
				}
				args := []string{style, "--all", "-o", "json"}
				e.tty = [3]bool{false, true, false}
				switch mode {
				case "streamed":
					e.tty = [3]bool{false, false, false}
				case "callall":
					args = []string{"every", style, "-o", "json"}
				}
				r := e.run("", args...)
				label := fmt.Sprintf("%s, %s, %s", edge.name, style, mode)
				if r.code != edge.exit {
					t.Errorf("%s: exit %d, want %d: %q %s", label, r.code, edge.exit, r.stdout, r.stderr)
					continue
				}
				if edge.code != "" && r.errLine(t).Code != edge.code {
					t.Errorf("%s: code %q, want %q: %s", label, r.errLine(t).Code, edge.code, r.stderr)
				}
				want := edge.printed
				if edge.exit == commandspec.ExitAPIError && mode == "streamed" {
					want = edge.pages[0].items // a streamed run printed the pages before
				}
				for _, id := range want {
					if !strings.Contains(r.stdout, `"`+id+`"`) {
						t.Errorf("%s: item %s is not printed: %q %s", label, id, r.stdout, r.stderr)
					}
				}
				if strings.Contains(r.stdout, "oops") || edge.exit == commandspec.ExitAPIError && mode != "streamed" && r.stdout != "" {
					t.Errorf("%s: printed a wrong-shaped page: %q", label, r.stdout)
				}
				if mode == "callall" && (partial != nil) != (edge.exit == commandspec.ExitPartial) {
					t.Errorf("%s: Result.Partial() = %v", label, partial)
				}
			}
		}
	}
}
