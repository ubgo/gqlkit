package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// filterSDL answers rows in one list, in edges and in an object, by every
// style; the page's facets are a second list, longer than any page.
const filterSDL = `
type Row { id: ID! live: Boolean! group: String! }
type Edge { node: Row }
type Data { rows: [Row!]! }
type Page { facets: [String!]! rows: [Row!]! edges: [Edge!]! data: Data! next: String }
type Query {
  off(limit: Int, offset: Int): Page!
  offs(limit: Int, offset: Int): [Row!]!
  num(page: Int, size: Int): Page!
  cur(limit: Int, after: String): Page!
}`

// filterShapes are Items of every kind of jq, over one page.
var filterShapes = []string{
	".rows", ".data.rows", "[.edges[].node]", ".edges | map(.node)", ".rows | map(.)",
	"[.rows[] | select(.live)]", ".rows | map(select(.live))", "[.edges[].node | select(.live)]", "[.edges[] | select(.node.live).node]",
	"[.data.rows[] | select(.live)]", ". as $p | [$p.rows[] | select(.live)]", `[.["rows"][] | select(.live)]`, "[.data | .rows[] | select(.live)]",
	".rows | unique_by(.group)", "[limit(1; .rows[])]", ".rows[:1]", ".rows | group_by(.group) | map(.[0])", "[.rows[] | {id}]", "[.rows[0] // empty]",

	"[first(.rows[] | select(.live))]", ".rows // [] | map(select(.live))", "[.rows[] as $r | $r | select(.live)]", "[reduce .rows[] as $r ([]; if $r.live then . + [$r] else . end) | .[]]",
}

// TestItemsThatFilterEndNoRun (blind test 8, J22): every kind of jq that
// gives a page's items × every style × which rows are live × --all, --limit ×
// a last page that is full or not. The rows printed are those the same jq
// gives over each page of the server in turn: how many a page keeps never
// says where the pages end or the next one starts.
func TestItemsThatFilterEndNoRun(t *testing.T) {
	matrix(t)
	t.Parallel()
	lives := map[string]func(i int) bool{
		"all": func(int) bool { return true }, "none": func(int) bool { return false },
		"not the first": func(i int) bool { return i != 0 }, "not the first page": func(i int) bool { return i > 1 }, "every other": func(i int) bool { return i%2 == 0 }, "the last": func(i int) bool { return i == 5 },
	}
	for i, items := range filterShapes {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			list := genListWith(t, filterSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name, m.Paging.PageSize = "acme", 2
				if err := do(
					m.Page(m.Field("off"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: items}),
					m.Page(m.Field("num"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "size", Items: items}),
					m.Page(m.Field("cur"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: ".next", Items: items}),
					m.Page(m.Field("offs"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "[.[] | select(.live)]"}),
				); err != nil {
					return err
				}
				for _, f := range []string{"off", "num", "cur"} {
					c := m.Field(f) // which asks for the whole page, whatever the jq reads
					c.Document = c.Document[:strings.LastIndex(c.Document, ") {")+3] + " facets next rows { id live group } edges { node { id live group } } data { rows { id live group } } } }"
					c.SelectPlaceholder, c.Output = "", nil
				}
				return nil
			}))
			for name, live := range lives {
				for _, total := range []int{5, 6} {
					for _, field := range []string{"off", "num", "cur", "offs"} {
						for _, limit := range []int{0, 2, 9} {
							checkFiltered(t, list, field, items, name, live, total, limit)
						}
					}
				}
			}
		})
	}
}

func checkFiltered(t *testing.T, list []byte, field, items, name string, live func(int) bool, total, limit int) {
	t.Helper()
	page := func(from, size int) any {
		rows, edges := []any{}, []any{}
		for i := from; i < min(from+size, total); i++ {
			row := map[string]any{"id": strconv.Itoa(i), "live": live(i), "group": strconv.Itoa(i % 2)}
			rows, edges = append(rows, row), append(edges, map[string]any{"node": row})
		}
		if field == "offs" {
			return rows
		}
		p := map[string]any{"facets": []any{"a", "b", "c", "d"}, "rows": rows, "edges": edges, "data": map[string]any{"rows": rows}, "next": nil}
		if from+size < total {
			p["next"] = strconv.Itoa(from + size)
		}
		return p
	}
	e := newEnv(t, list)
	starts, size := []int{}, 2
	e.fake.handlers[field] = func(r gqlReq) (int, string, map[string]string) {
		num := func(name string, or int) int {
			if n, ok := r.Variables[name].(float64); ok {
				return int(n)
			}
			return or
		}
		size = num("limit", num("size", 2))
		from := num("offset", (num("page", 1)-1)*size)
		if at, ok := r.Variables["after"].(string); ok {
			from, _ = strconv.Atoi(at)
		}
		starts = append(starts, from)
		b, _ := json.Marshal(map[string]any{"data": map[string]any{field: page(from, size)}})
		return 200, string(b), nil
	}
	args := []string{field, "--all"}
	if limit > 0 {
		args = append(args, "--limit", strconv.Itoa(limit))
	}
	r := e.run("", append(args, "--jq", ".[].id")...)
	if field == "offs" {
		items = "[.[] | select(.live)]"
	}
	// What the same jq gives over the pages the run asked for, which must
	// follow each other to the end or to the limit.
	want, at := []string{}, 0
	for i := 0; at < total && (limit == 0 || len(want) < limit); i++ {
		n := 2
		if limit > 0 && field != "num" {
			n = limit - len(want) // --limit is the page size too
		}
		got, _, err := jqx.One("("+items+") | map(.id)", page(at, n), nil)
		if err != nil {
			t.Fatal(err)
		}
		if i >= len(starts) || starts[i] != at {
			t.Errorf("%s %s, %s live of %d, limit %d: pages asked at %v, want one at %d", field, items, name, total, limit, starts, at)
			return
		}
		for _, id := range got.([]any) {
			if limit == 0 || len(want) < limit {
				want = append(want, fmt.Sprint(id))
			}
		}
		at += n
	}
	if got := strings.Fields(strings.ReplaceAll(r.stdout, `"`, "")); r.code != 0 || !slices.Equal(got, want) {
		t.Errorf("%s %s, %s live of %d, limit %d: exit %d, %v, want %v %s", field, items, name, total, limit, r.code, got, want, r.stderr)
	}
}
