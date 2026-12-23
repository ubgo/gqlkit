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

// TestANullItemIsAnItem (blind test 8, J59): a null among the items counts
// and prints alike whether the items are a list of the page (nodes) or a
// field of each edge × which are null × plain items, --all, --limit × what
// counts or prints them.
func TestANullItemIsAnItem(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := genListWith(t, `
type Row { id: ID! }
type Edge { node: Row }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Nodes { nodes: [Row]! pageInfo: PageInfo! }
type Edges { edges: [Edge]! pageInfo: PageInfo! }
type Query { nodes(first: Int, after: String): Nodes! edges(first: Int, after: String): Edges! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 2
		relay := commandspec.PagingSpec{Style: commandspec.PagingRelay}
		return do(m.Rename("nodes", "nodes"), m.Rename("edges", "edges"), m.Page(m.Field("nodes"), relay), m.Page(m.Field("edges"), relay))
	}))
	for _, nulls := range [][]int{{0}, {1}, {4}, {0, 1}, {2, 3}, {0, 1, 2, 3, 4}} {
		for _, edge := range []bool{false, true} { // the edge itself is null
			for _, flags := range []string{"--all", "--limit 1", "--limit 3", "--all --limit 4", ""} {
				for _, out := range []string{"", "--jq length", "--jq map(.id)", "--output table", "--output yaml"} {
					var got [2]result
					for i, field := range []string{"nodes", "edges"} {
						e := newEnv(t, list)
						e.fake.handlers[field] = nullPages(field, nulls, edge)
						line := strings.TrimSpace(field + " " + flags + " " + out)
						if flags == "" && !strings.HasPrefix(out, "--output ") {
							continue // the page as it is, not its items
						}
						got[i] = e.run("", strings.Fields(line)...)
						if got[i].code == commandspec.ExitUsage {
							t.Fatalf("%s: %s", line, got[i].stderr)
						}
					}
					if got[0].code != got[1].code || got[0].stdout != got[1].stdout && flags != "" {
						t.Errorf("%s %s, null at %v, edge %v: nodes give exit %d %q, edges exit %d %q", flags, out, nulls, edge, got[0].code, got[0].stdout, got[1].code, got[1].stdout)
					}
					if want := map[string]string{"--all": "5\n", "--limit 1": "1\n", "--limit 3": "3\n", "--all --limit 4": "4\n"}[flags]; out == "--jq length" && want != "" && got[0].stdout != want {
						t.Errorf("%s, null at %v: %q items, want %q", flags, nulls, got[0].stdout, want)
					}
				}
			}
		}
	}
}

// nullPages answers five rows in pages, those at nulls null.
func nullPages(field string, nulls []int, edge bool) func(gqlReq) (int, string, map[string]string) {
	return func(r gqlReq) (int, string, map[string]string) {
		first, _ := r.Variables["first"].(float64)
		from := 0
		_, _ = fmt.Sscan(fmt.Sprint(r.Variables["after"]), &from)
		end := min(from+int(first), 5)
		if first == 0 {
			end = 5
		}
		rows := []any{}
		for i := from; i < end; i++ {
			var row any = map[string]any{"id": fmt.Sprintf("r%d", i)}
			if slices.Contains(nulls, i) {
				row = nil
			}
			if field == "edges" && (row != nil || !edge) {
				row = map[string]any{"node": row}
			}
			rows = append(rows, row)
		}
		b, _ := json.Marshal(map[string]any{"data": map[string]any{field: map[string]any{
			field: rows, "pageInfo": map[string]any{"hasNextPage": end < 5, "endCursor": fmt.Sprint(end)},
		}}})
		return 200, string(b), nil
	}
}

// TestAPagedNullAnswerIsNotFound (blind test 8, J21): a query for one
// nullable object that answers null found nothing, exit 5, paged or not ×
// every style × plain, --all, --limit, the handler's CallAll. A list that is
// null is an empty one, and an answer the schema says is never null stays
// what it was.
func TestAPagedNullAnswerIsNotFound(t *testing.T) {
	t.Parallel()
	for returns, notFound := range map[string]bool{"Page": true, "Page!": false, "[Row!]": false} {
		for style, spec := range map[string]commandspec.PagingSpec{
			"offset":  {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"},
			"page":    {Style: commandspec.PagingPage, Limit: "limit", Page: "page"},
			"cursor":  {Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: ".next"},
			"unpaged": {},
		} {
			spec.Items = ".rows"
			if returns == "[Row!]" {
				if spec.Items = "."; style == "cursor" {
					continue
				}
			}
			list := genListWith(t, `type Row { id: ID! } type Page { rows: [Row!]! next: String }
type Query { list(limit: Int, offset: Int, page: Int, after: String): `+returns+` }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Add(&commandspec.Command{Name: "count", Kind: commandspec.KindCustom, Summary: "Count", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
				if err := m.Rename("list", "list"); err != nil || style == "unpaged" {
					return err
				}
				return m.Page(m.Field("list"), spec)
			}))
			for _, line := range []string{"list", "list --all", "list --limit 2", "list --all --jq length", "count"} {
				if style == "unpaged" && line != "list" {
					continue
				}
				e := newEnv(t, list)
				e.fake.on("list", "null")
				e.setup = func(a *App) {
					a.Handle("count", func(c *Ctx) error { _, err := c.CallAll("list", nil); return err })
				}
				r := e.run("", strings.Fields(line)...)
				if (r.code == commandspec.ExitNotFound) != notFound || notFound && !strings.Contains(r.stderr, `"code":"not_found","message":"list found nothing"`) {
					t.Errorf("%s, %s, %s: exit %d, not found is %v: %s%s", returns, style, line, r.code, notFound, r.stdout, r.stderr)
				}
			}
		}
	}
}
