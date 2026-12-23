package commands

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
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
type RelConn { edges: [ItemEdge!]! pageInfo: PageInfo! totalCount: Int! }
type CurPage { items: [Item!]! next: String hasMore: Boolean! totalCount: Int! }
type BarePage { items: [Item!]! next: String totalCount: Int! }
type PgPage { rows: [Item!]! hasMore: Boolean! totalCount: Int! }
type TpPage { rows: [Item!]! totalPages: Int! totalCount: Int! }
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
	return pagingListSized(t, 1)
}

// pagingListSized is pagingEdgesList with pages of size items.
func pagingListSized(t *testing.T, size int) []byte {
	t.Helper()
	return genListWith(t, pagingEdgesSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", size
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

// pagingStyles are the commands of pagingEdgesList, one per paging style.
var pagingStyles = []string{"rel", "cur", "bare", "pg", "tp", "off"}

// pagedServer answers a style's command from a list of total items
// (x1, x2, ...), honouring the page size and position each request asks
// for, as a real API does. It records every page size asked for.
type pagedServer struct {
	style string
	total int
	// unsaid is the page size of a request that names none; zero: pages
	// count from 0.
	unsaid int
	zero   bool
	mu     sync.Mutex
	sizes  []int
}

// sizeVar and the position variables of each style in pagingEdgesSDL.
func (s *pagedServer) sizeVar() string {
	switch s.style {
	case "rel":
		return "first"
	case "pg", "tp":
		return "perPage"
	}
	return "limit"
}

func (s *pagedServer) handle(r gqlReq) (int, string, map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	num := func(name string) int {
		n, ok := r.Variables[name].(float64)
		if !ok && name == "page" {
			return commandspec.DefaultPageStart
		}
		return int(n)
	}
	size := num(s.sizeVar())
	if size == 0 {
		size = s.unsaid
	}
	s.sizes = append(s.sizes, size)
	from := 0
	switch s.style {
	case "rel", "cur", "bare":
		cursor, _ := r.Variables[map[bool]string{true: "after", false: "cursor"}[s.style == "rel"]].(string)
		_, _ = fmt.Sscanf(cursor, "c%d", &from)
	case "pg", "tp":
		from = (num("page") - commandspec.DefaultPageStart) * size
		if s.zero {
			from += size
		}
	case "off":
		from = num("offset")
	}
	end := min(from+size, s.total)
	var ids []string
	for i := from; i < end; i++ {
		ids = append(ids, fmt.Sprintf("x%d", i+1))
	}
	more := end < s.total
	cursor := "-"
	if more {
		cursor = fmt.Sprintf("c%d", end)
	}
	pages := (s.total + size - 1) / max(size, 1)
	return 200, `{"data":{"` + s.style + `":` + edgePage{items: ids, more: more, cursor: cursor, total: pages}.body(s.style) + `}}`, nil
}

// itemIDs are the x<n> ids a run printed, in order.
func itemIDs(stdout string) []string {
	return regexp.MustCompile(`"(x\d+)"`).FindAllString(stdout, -1)
}

// wantIDs are the quoted ids x1..xn.
func wantIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(`"x%d"`, i+1)
	}
	return out
}

// TestLimitAloneGivesNItems (class guard, E4 of blind test 4): --limit N
// without --all gives N items, exactly as --all --limit N, for every
// paging style and N below, equal to and above a page: collected on a
// terminal, streamed in a pipe, and through --jq over the collected list.
// No page asks for more than N items. --limit 3 alone printed the
// server's first page object, and --jq 'map(.name)' over it failed with
// exit 12.
func TestLimitAloneGivesNItems(t *testing.T) {
	t.Parallel()
	const page, total = 3, 7
	list := pagingListSized(t, page)
	for _, style := range pagingStyles {
		for _, n := range []int{page - 1, page, page + 2} {
			for _, all := range []bool{false, true} {
				for _, mode := range []string{"collected", "streamed", "jq"} {
					e := newEnv(t, list)
					srv := &pagedServer{style: style, total: total}
					e.fake.handlers[style] = srv.handle
					e.setup = everyHandler(new(error))
					args := []string{style, "--limit", fmt.Sprint(n), "-o", "json"}
					if all {
						args = append(args, "--all")
					}
					e.tty = [3]bool{false, true, false}
					switch mode {
					case "streamed":
						e.tty = [3]bool{false, false, false}
					case "jq":
						args = append(args, "--jq", `map(.id) | join(",")`)
					}
					r := e.run("", args...)
					label := fmt.Sprintf("%s --limit %d (all %v, %s)", style, n, all, mode)
					if r.code != 0 {
						t.Errorf("%s: exit %d: %q %s", label, r.code, r.stdout, r.stderr)
						continue
					}
					want := wantIDs(n)
					if mode == "jq" {
						if got := strings.TrimSpace(r.stdout); got != strings.ReplaceAll(strings.Join(want, ","), `"`, "") && got != `"`+strings.ReplaceAll(strings.Join(want, ","), `"`, "")+`"` {
							t.Errorf("%s: printed %q, want the %d ids", label, r.stdout, n)
						}
					} else if got := itemIDs(r.stdout); !slices.Equal(got, want) {
						t.Errorf("%s: printed %v, want %v: %q", label, got, want, r.stdout)
					}
					if strings.Contains(r.stdout, "pageInfo") || strings.Contains(r.stdout, "totalPages") {
						t.Errorf("%s: printed the page object, not the items: %q", label, r.stdout)
					}
					for _, size := range srv.sizes {
						if size > n || size < 1 {
							t.Errorf("%s: a page asked for %d items (sizes %v)", label, size, srv.sizes)
						}
					}
				}
			}
		}
	}
}

// TestMaxItemsCapEndsWithExit11 (class guard, E5 of blind test 4): the
// list's Paging.MaxItems stop ends a run that reached it while more
// items follow with exit 11 (paging_capped), after the items read print,
// and Result.Partial reports it; a list that fits exactly ends with exit
// 0; an explicit --limit above the cap raises it for that run. Every
// paging style, collected, streamed and through c.CallAll. The cap ended
// with exit 0 and a note, and --limit 15000 was cut to 10000 without an
// error.
func TestMaxItemsCapEndsWithExit11(t *testing.T) {
	t.Parallel()
	const page, capped = 3, 5
	list := pagingListSized(t, page)
	cases := []struct {
		name    string
		total   int
		args    []string
		code    string
		exit    int
		printed int
	}{
		{name: "cap reached, more follow", total: 8, args: []string{"--all"}, code: commandspec.CodePagingCapped, exit: commandspec.ExitPartial, printed: capped},
		{name: "list fits the cap", total: capped - 1, args: []string{"--all"}, printed: capped - 1},
		{name: "list ends at the cap", total: capped, args: []string{"--all"}, printed: capped},
		{name: "--limit below the cap", total: 8, args: []string{"--limit", "4"}, printed: 4},
		{name: "--limit above the cap", total: 9, args: []string{"--limit", "8"}, printed: 8},
		{name: "--all --limit above the cap", total: 9, args: []string{"--all", "--limit", "8"}, printed: 8},
	}
	for _, tc := range cases {
		for _, style := range pagingStyles {
			for _, mode := range []string{"collected", "streamed", "callall"} {
				if mode == "callall" && len(tc.args) > 1 {
					continue // CallAll takes no --limit
				}
				e := newEnv(t, list)
				e.edit = func(l *commandspec.List) { l.Paging.MaxItems = capped }
				srv := &pagedServer{style: style, total: tc.total}
				e.fake.handlers[style] = srv.handle
				var partial error
				e.setup = everyHandler(&partial)
				args := append([]string{style, "-o", "json"}, tc.args...)
				e.tty = [3]bool{false, true, false}
				switch mode {
				case "streamed":
					e.tty = [3]bool{false, false, false}
				case "callall":
					args = []string{"every", style, "-o", "json"}
				}
				r := e.run("", args...)
				label := fmt.Sprintf("%s, %s, %s", tc.name, style, mode)
				if r.code != tc.exit {
					t.Errorf("%s: exit %d, want %d: %q %s", label, r.code, tc.exit, r.stdout, r.stderr)
					continue
				}
				if tc.code != "" && r.errLine(t).Code != tc.code {
					t.Errorf("%s: code %q, want %q: %s", label, r.errLine(t).Code, tc.code, r.stderr)
				}
				if got, want := itemIDs(r.stdout), wantIDs(tc.printed); !slices.Equal(got, want) {
					t.Errorf("%s: printed %v, want %v", label, got, want)
				}
				if mode == "callall" && (partial != nil) != (tc.exit == commandspec.ExitPartial) {
					t.Errorf("%s: Result.Partial() = %v", label, partial)
				}
			}
		}
	}
}

// TestPagedSelectionKeepsConnectionScalars (class guard, E6 of blind
// test 4): a paged command's default selection keeps the connection's own
// scalars (totalCount) beside the items, and --select, which replaces
// only the item selection, keeps them too, for every paging style whose
// answer is an object (an offset list has none). Relay selected only
// edges and pageInfo, so totalCount could never be read.
func TestPagedSelectionKeepsConnectionScalars(t *testing.T) {
	t.Parallel()
	list := pagingEdgesList(t)
	for _, style := range []string{"rel", "cur", "bare", "pg", "tp"} {
		for _, sel := range [][]string{nil, {"--select", "id"}} {
			e := newEnv(t, list)
			e.setup = everyHandler(new(error))
			r := e.run("", append([]string{style, "--dry-run"}, sel...)...)
			if r.code != 0 {
				t.Errorf("%s %v: exit %d: %s", style, sel, r.code, r.stderr)
				continue
			}
			if !strings.Contains(r.stdout, "totalCount") {
				t.Errorf("%s %v: the document does not select totalCount: %s", style, sel, r.stdout)
			}
		}
	}
}

// everyHandler registers pagingEdgesList's "every" command: c.CallAll of
// the command named, its Result.Partial kept in partial.
func everyHandler(partial *error) func(a *App) {
	return func(a *App) {
		a.Handle("every", func(c *Ctx) error {
			r, err := c.CallAll(c.Args[0], nil)
			if err != nil {
				return err
			}
			*partial = r.Partial()
			return c.Print(r)
		})
	}
}
