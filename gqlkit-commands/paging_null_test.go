package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pagingNullSDL has a nullable page of every paging style, its end marker
// at the top of the page or in an object beside the items.
const pagingNullSDL = `
type Item { id: ID! }
type PageInfo { hasNextPage: Boolean endCursor: String }
type ItemEdge { node: Item cursor: String }
type Nodes { nodes: [Item] pageInfo: PageInfo }
type Edges { edges: [ItemEdge] pageInfo: PageInfo }
type Cur { items: [Item] next: String hasMore: Boolean }
type Bare { items: [Item] next: String }
type Meta { hasMore: Boolean total: Int }
type Num { rows: [Item] hasMore: Boolean totalPages: Int meta: Meta }
type Query {
  nodes(first: Int, after: String): Nodes
  edges(first: Int, after: String): Edges
  cur(limit: Int, cursor: String): Cur
  bare(limit: Int, cursor: String): Bare
  more(page: Int, perPage: Int): Num
  moreonly(page: Int): Num
  total(page: Int, perPage: Int): Num
  totalonly(page: Int): Num
  short(page: Int, perPage: Int): Num
  off(limit: Int, offset: Int): [Item]
  offobj(limit: Int, offset: Int): Num
}
`

func pagingNullList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, pagingNullSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 2
		m.Add(&commandspec.Command{Name: "every", Kind: commandspec.KindCustom, Summary: "Read every page of a command", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"command"}}})
		page := func(field string, s commandspec.PagingSpec) error {
			s.Style, s.Page, s.Items = commandspec.PagingPage, "page", ".rows"
			return m.Page(m.Field(field), s)
		}
		return errors.Join(
			m.Page(m.Field("nodes"), commandspec.PagingSpec{Style: commandspec.PagingRelay}),
			m.Page(m.Field("edges"), commandspec.PagingSpec{Style: commandspec.PagingRelay}),
			m.Page(m.Field("cur"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", HasNext: ".hasMore", Items: ".items"}),
			m.Page(m.Field("bare"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"}),
			page("more", commandspec.PagingSpec{Limit: "perPage", HasNext: ".meta.hasMore"}),
			page("moreonly", commandspec.PagingSpec{HasNext: ".hasMore"}),
			page("total", commandspec.PagingSpec{Limit: "perPage", TotalPages: ".totalPages"}),
			page("totalonly", commandspec.PagingSpec{TotalPages: ".meta.total"}),
			page("short", commandspec.PagingSpec{Limit: "perPage"}),
			m.Page(m.Field("off"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
			m.Page(m.Field("offobj"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".rows"}),
		)
	}))
}

// nullPage is page n (from 1) of a list of three pages of two items (x1 to
// x6), as command cmd's server answers it, before a fault.
func nullPage(cmd string, n int) map[string]any {
	var rows []any
	if n <= 3 {
		rows = []any{map[string]any{"id": fmt.Sprint("x", 2*n-1)}, map[string]any{"id": fmt.Sprint("x", 2*n)}}
	} else {
		rows = []any{}
	}
	cursor := any(fmt.Sprint("c", n))
	if n >= 3 {
		cursor = nil
	}
	switch cmd {
	case "nodes":
		return map[string]any{"nodes": rows, "pageInfo": map[string]any{"hasNextPage": n < 3, "endCursor": cursor}}
	case "edges":
		edges := []any{}
		for _, r := range rows {
			edges = append(edges, map[string]any{"node": r, "cursor": "c"})
		}
		return map[string]any{"edges": edges, "pageInfo": map[string]any{"hasNextPage": n < 3, "endCursor": cursor}}
	case "cur", "bare":
		return map[string]any{"items": rows, "next": cursor, "hasMore": n < 3}
	}
	return map[string]any{"rows": rows, "hasMore": n < 3, "totalPages": 3, "meta": map[string]any{"hasMore": n < 3, "total": 3}}
}

// nullFields are the parts of each command's page its paging reads, as
// paths of the page ("" the page itself; "edges.node" every edge's node).
var nullFields = map[string][]string{
	"nodes":     {"", "nodes", "pageInfo", "pageInfo.hasNextPage", "pageInfo.endCursor"},
	"edges":     {"", "edges", "edges.node", "pageInfo", "pageInfo.hasNextPage", "pageInfo.endCursor"},
	"cur":       {"", "items", "next", "hasMore"},
	"bare":      {"", "items", "next"},
	"more":      {"", "rows", "meta", "meta.hasMore"},
	"moreonly":  {"", "rows", "hasMore"},
	"total":     {"", "rows", "totalPages"},
	"totalonly": {"", "rows", "meta", "meta.total"},
	"short":     {"", "rows"},
	"offobj":    {"", "rows"},
	"off":       {""},
}

// endsClean are the faults after which a run ends with exit 0 and fewer
// items than the server has, because the answer says so in the words the
// style reads as its end: an empty (null) list where no page claimed more
// follow, and no next cursor in a cursor style that has no hasNext. A null
// first page is an empty list. Everything else a fault leaves unread is
// exit 11 or 1.
func endsClean(cmd, field, fault string, at int) bool {
	if fault == "wrong" {
		return false
	}
	switch {
	case field == "" && at == 1 && fault == "null":
		return true
	case field == "" && cmd == "off" && fault == "null", field == "rows" && (cmd == "short" || cmd == "offobj"):
		return true
	case cmd == "bare":
		return field == "next" || field == "items"
	}
	return false
}

// spoil puts a fault at a path of a page and gives the page back: "null",
// "missing" (the key is not there) or "wrong" (a value of no kind the
// paging takes there).
func spoil(page map[string]any, field, fault string) any {
	bad := map[string]any{"nodes": "oops", "edges": "oops", "items": "oops", "rows": "oops", "node": "oops", "pageInfo": []any{}, "meta": []any{}, "hasNextPage": "yes", "hasMore": "yes", "endCursor": true, "next": map[string]any{"a": 1}, "totalPages": 2.5, "total": "3"}
	put := func(o map[string]any, k string) {
		switch fault {
		case "null":
			o[k] = nil
		case "missing":
			delete(o, k)
		case "wrong":
			o[k] = bad[k]
		}
	}
	if field == "" {
		return map[string]any{"null": nil, "wrong": "oops"}[fault]
	}
	parent, leaf, nested := strings.Cut(field, ".")
	switch o := page[parent].(type) {
	case []any:
		for _, e := range o {
			if nested {
				put(e.(map[string]any), leaf)
			}
		}
		if !nested {
			put(page, parent)
		}
	case map[string]any:
		if nested {
			put(o, leaf)
		} else {
			put(page, parent)
		}
	default:
		put(page, parent)
	}
	return page
}

// TestNoPagingFaultCutsTheListSilently (class guard, F60 of blind test 5):
// every paging style × every part of a page its paging reads × null,
// missing or of the wrong kind × on the first, a later and the last page ×
// collected, streamed and c.CallAll. A run that ends with exit 0 printed
// every item the server has but those in the spoiled part (or the answer
// says, in the style's own words, that it ends: endsClean); any other run
// ends with exit 11 (5 where the first page is null) or, for a wrong kind,
// exit 1, and no wrong value is
// printed. --all ended with exit 0 and a cut list on a null page and on a
// null hasNext, totalPages or the object that holds one.
func TestNoPagingFaultCutsTheListSilently(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := pagingNullList(t)
	for cmd, fields := range nullFields {
		for _, field := range fields {
			for _, fault := range []string{"null", "missing", "wrong"} {
				for at := 1; at <= 3; at++ {
					for _, mode := range []string{"collected", "streamed", "callall"} {
						label := fmt.Sprintf("%s: %s %q on page %d, %s", cmd, fault, field, at, mode)
						e := newEnv(t, list)
						n := 0
						e.fake.handlers[cmd] = func(gqlReq) (int, string, map[string]string) {
							n++
							page := any(nullPage(cmd, n))
							if cmd == "off" {
								page = nullPage(cmd, n)["rows"]
							}
							if n == at {
								if field == "" && fault == "missing" {
									return 200, `{"data":{}}`, nil
								}
								page = spoil(nullPage(cmd, n), field, fault)
							}
							return 200, `{"data":{"` + cmd + `":` + mustJSON(t, page) + `}}`, nil
						}
						var partial error
						e.setup = everyHandler(&partial)
						args := []string{cmd, "--all", "-o", "json"}
						e.tty = [3]bool{false, mode == "collected", false}
						if mode == "callall" {
							args = []string{"every", cmd, "-o", "json"}
						}
						r := e.run("", args...)
						got := itemIDs(r.stdout)
						var want []string
						for i := 1; i <= 6; i++ {
							lost := (i+1)/2 == at && (field == "" || field == "nodes" || field == "edges" || field == "edges.node" || field == "items" || field == "rows")
							if !lost {
								want = append(want, fmt.Sprintf(`"x%d"`, i))
							}
						}
						switch {
						case field == "" && fault == "null" && at == 1 && cmd != "off":
							// The object of the page is not there: not found, as unpaged.
							if r.code != commandspec.ExitNotFound || r.stdout != "" {
								t.Errorf("%s: exit %d %q %s, want 5", label, r.code, r.stdout, r.stderr)
							}
						case r.code == 0 && !slices.Equal(got, want) && !endsClean(cmd, field, fault, at):
							t.Errorf("%s: exit 0 with %v of %v (%d requests)", label, got, want, n)
						case r.code == 0 && fault == "wrong" && at == 3 && (strings.HasSuffix(field, "endCursor") || field == "next" && cmd == "cur"):
							// hasNext is false there, so the cursor is not read.
						case r.code == 0 && fault == "wrong":
							t.Errorf("%s: exit 0", label)
						case r.code == commandspec.ExitAPIError:
							if code := r.errLine(t).Code; code != commandspec.CodeAPIError || fault == "null" || fault == "missing" && field != "" {
								t.Errorf("%s: exit 1 %s", label, r.stderr)
							}
						case r.code != 0 && r.code != commandspec.ExitPartial:
							t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
						}
						if strings.Contains(r.stdout+r.stderr, "oops") {
							t.Errorf("%s: a wrong value got out: %q %s", label, r.stdout, r.stderr)
						}
						if r.code == commandspec.ExitPartial && len(got) < 2*(at-1) {
							t.Errorf("%s: exit 11 printed %v, not the %d items before", label, got, 2*(at-1))
						}
						if mode == "callall" && (partial != nil) != (r.code == commandspec.ExitPartial) {
							t.Errorf("%s: Result.Partial() = %v with exit %d", label, partial, r.code)
						}
					}
				}
			}
		}
	}
}

// TestUnsaidEndOfPages: what a run does when a page does not say whether
// more follow (F60), request by request.
func TestUnsaidEndOfPages(t *testing.T) {
	t.Parallel()
	list := pagingNullList(t)
	for _, tc := range []struct {
		name, cmd string
		pages     []string
		asked     int
		code      string
		says      string
	}{
		{"null page after a claim", "nodes", []string{`{"nodes":[{"id":"x1"}],"pageInfo":{"hasNextPage":true,"endCursor":"a"}}`, `null`}, 2, commandspec.CodePagingCut, "page 2 is null"},
		{"null hasNext, a cursor: followed to the empty page", "nodes", []string{`{"nodes":[{"id":"x1"}],"pageInfo":{"hasNextPage":null,"endCursor":"a"}}`, `{"nodes":[],"pageInfo":{"hasNextPage":null,"endCursor":null}}`}, 2, "", ""},
		{"no pageInfo", "nodes", []string{`{"nodes":[{"id":"x1"},{"id":"x2"}],"pageInfo":null}`}, 1, commandspec.CodePagingCut, "does not say whether more pages follow"},
		{"an empty page after a claim", "nodes", []string{`{"nodes":[{"id":"x1"}],"pageInfo":{"hasNextPage":true,"endCursor":"a"}}`, `{"nodes":[],"pageInfo":null}`}, 2, commandspec.CodePagingCut, "was empty"},
		{"full page, no total: the next page is asked for", "total", []string{`{"rows":[{"id":"x1"},{"id":"x2"}],"totalPages":null}`, `{"rows":[{"id":"x3"}],"totalPages":null}`}, 2, "", ""},
		{"full page, no meta: the next page is asked for", "more", []string{`{"rows":[{"id":"x1"},{"id":"x2"}],"meta":null}`, `{"rows":[],"meta":null}`}, 2, "", ""},
		{"no total and no page size", "totalonly", []string{`{"rows":[{"id":"x1"}],"meta":null}`}, 1, commandspec.CodePagingCut, "does not say whether more pages follow"},
		{"a later page without the total keeps the earlier one", "total", []string{`{"rows":[{"id":"x1"}],"totalPages":3}`, `{"rows":[{"id":"x2"}],"totalPages":null}`, `{"rows":[{"id":"x3"}],"totalPages":3}`}, 3, "", ""},
		{"nodes that are null are still a page", "edges", []string{`{"edges":[{"node":null},{"node":null}],"pageInfo":{"hasNextPage":true,"endCursor":"a"}}`, `{"edges":[{"node":{"id":"x1"}}],"pageInfo":{"hasNextPage":false,"endCursor":null}}`}, 2, "", ""},
		{"half a page", "total", []string{`{"rows":[{"id":"x1"}],"totalPages":2.5}`}, 1, commandspec.CodeAPIError, "not a whole number"},
		{"fewer than no pages", "total", []string{`{"rows":[{"id":"x1"}],"totalPages":-1}`}, 1, commandspec.CodeAPIError, "not a whole number"},
	} {
		e := newEnv(t, list)
		n := 0
		e.fake.handlers[tc.cmd] = func(gqlReq) (int, string, map[string]string) {
			n++
			return 200, `{"data":{"` + tc.cmd + `":` + tc.pages[min(n, len(tc.pages))-1] + `}}`, nil
		}
		e.setup = everyHandler(new(error))
		r := e.run("", tc.cmd, "--all", "-o", "json")
		if n != tc.asked {
			t.Errorf("%s: %d requests, want %d", tc.name, n, tc.asked)
		}
		if tc.code == "" {
			if r.code != 0 {
				t.Errorf("%s: exit %d %s", tc.name, r.code, r.stderr)
			}
			continue
		}
		if e := r.errLine(t); e.Code != tc.code || !strings.Contains(e.Message, tc.says) {
			t.Errorf("%s: exit %d %s, want %s saying %q", tc.name, r.code, r.stderr, tc.code, tc.says)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
