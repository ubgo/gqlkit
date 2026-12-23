package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// keepSDL pages items in every place a page may hold them: fields of its
// own (nodes), an edge's node, an object's list, a list of plain words.
const keepSDL = `type Query {
	conn(first: Int, after: String): Conn!
	list(limit: Int, offset: Int): [Item!]!
}
type Conn { total: Int edges: [Edge!]! nodes: [Item!]! data: Data words: [String!]! pageInfo: PageInfo! }
type Data { rows: [Item!] more: More! }
type More { next: String }
type Edge { cursor: String node: Item }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Item { id: ID! name: String live: Boolean owner: Owner }
type Owner { id: ID! name: String }`

// keepItems are jq texts for Items; reads are the item's fields they read,
// whole where --select stays the page's own selection.
var keepItems = []struct {
	items string
	reads []string
	whole bool
}{
	{items: ".nodes"},
	{items: ".nodes // []"},
	{items: "[.nodes[]]"},
	{items: "[.edges[].node]"},
	{items: "[.edges[] | .node]"},
	{items: ".edges | map(.node)"},
	{items: ".data.rows"},
	{items: ".data.rows // []"},
	{items: "[.nodes[] | select(.live)]", reads: []string{"live"}},
	{items: `[.nodes[] | select(.owner.name != "x")]`, reads: []string{"owner { name }"}},
	{items: ".nodes | sort_by(.name)", reads: []string{"name"}},
	{items: "[.nodes[] | {id, n: .name}]", whole: true},
	{items: ".words", whole: true},
}

// keepNext are the ways a page of conn tells the next cursor; item is the
// item's field it reads.
var keepNext = []struct{ hasNext, next, item string }{
	{".pageInfo.hasNextPage", ".pageInfo.endCursor", ""},
	{"", ".data.more.next", ""},
	{"", ".nodes[-1].id", "id"},
	{"", ".nodes | last | .id", "id"},
}

// keepList pages a list of keepSDL.
func keepList(t *testing.T, field string, spec commandspec.PagingSpec) []byte {
	t.Helper()
	return genList(t, keepSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Page(m.Field(field), spec)
	}))
}

// keepServer answers 4 items in pages of 2 with the fields asked for.
func keepServer(r gqlReq) (int, string, map[string]string) {
	at := 0
	if a, ok := r.Variables["after"].(string); ok {
		_, _ = fmt.Sscanf(a, "i%d", &at)
	}
	nodes, edges, words := []any{}, []any{}, []any{}
	for i := at + 1; i <= min(at+2, 4); i++ {
		it := map[string]any{"id": fmt.Sprint("i", i), "name": fmt.Sprint("n", i), "live": true, "owner": map[string]any{"id": "o1", "name": "alice"}}
		nodes, edges, words = append(nodes, it), append(edges, map[string]any{"cursor": it["id"], "node": it}), append(words, it["id"])
	}
	var end any
	if at+2 < 4 {
		end = fmt.Sprint("i", at+2)
	}
	b, _ := json.Marshal(map[string]any{"data": map[string]any{"conn": map[string]any{
		"total": 4, "edges": edges, "nodes": nodes, "words": words, "data": map[string]any{"rows": nodes, "more": map[string]any{"next": end}},
		"pageInfo": map[string]any{"hasNextPage": end != nil, "endCursor": end},
	}}})
	return 200, string(b), nil
}

// TestSelectOnEveryPagedItems (class guard, I15 of blind test 7): every jq
// for Items × every place the next cursor is read × no selection, m.Select
// of an item, --select with what the paging reads, --select without it ×
// --all and one page. A selection is always one item's; every run gives all
// four items with the fields asked for, or is exit 2 with nothing sent.
// Before, --select and m.Select replaced the whole page's selection wherever
// Items was more than one field name.
func TestSelectOnEveryPagedItems(t *testing.T) {
	t.Parallel()
	for _, it := range keepItems {
		for _, nx := range keepNext {
			if nx.item != "" && !strings.Contains(it.items, ".nodes") {
				continue // the cursor is read off the items printed
			}
			at := fmt.Sprintf("Items %s, Next %s", it.items, nx.next)
			reads := append([]string{"id"}, it.reads...)
			spec := commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", HasNext: nx.hasNext, Next: nx.next, Items: it.items}
			for _, chosen := range []string{"", strings.Join(reads, " ")} {
				if chosen != "" && it.whole {
					continue
				}
				list := genList(t, keepSDL, commandgen.Hook(func(m *commandgen.Model) error {
					m.App.Name, m.Paging.PageSize = "acme", 2
					c := m.Field("conn")
					if err := m.Select(c, chosen); err != nil {
						return err
					}
					return m.Page(c, spec)
				}))
				run := func(args ...string) (result, int) {
					e := newEnv(t, list)
					e.fake.handlers["conn"] = keepServer
					r := e.run("", append([]string{"conn", "list"}, args...)...)
					return r, len(e.fake.requests())
				}
				if r, _ := run("--all"); r.code != 0 || strings.Count(r.stdout, "\n") != 4 {
					t.Errorf("%s, m.Select %q: --all: exit %d %q %s", at, chosen, r.code, r.stdout, r.stderr)
				}
				if it.whole {
					// The page's own selection: what the paging reads must stay.
					if r, sent := run("--all", "--select", "total"); r.code != 2 || sent != 0 {
						t.Errorf("%s: --select total: exit %d, %d requests %s", at, r.code, sent, r.stderr)
					}
					continue
				}
				if r, _ := run("--all", "--select", strings.Join(reads, " ")); r.code != 0 || strings.Count(r.stdout, "\n") != 4 || !strings.Contains(r.stdout, `"i4"`) {
					t.Errorf("%s, m.Select %q: --all --select %q: exit %d %q %s", at, chosen, reads, r.code, r.stdout, r.stderr)
				}
				// live alone: every other field the paging reads is missing.
				ok := nx.item == "" && (len(it.reads) == 0 || it.reads[0] == "live")
				r, sent := run("--all", "--select", "live")
				if ok && (r.code != 0 || r.stdout != strings.Repeat(`{"live":true}`+"\n", 4)) || !ok && (r.code != 2 || sent != 0) {
					t.Errorf("%s, m.Select %q: --all --select live: exit %d, %d requests %q %s", at, chosen, r.code, sent, r.stdout, r.stderr)
				}
				// One page prints as sent: the paging reads nothing.
				if r, _ := run("--select", "live"); r.code != 0 || !strings.Contains(r.stdout, `{"live":true}`) {
					t.Errorf("%s, m.Select %q: --select live: exit %d %q %s", at, chosen, r.code, r.stdout, r.stderr)
				}
			}
		}
	}
}

// TestSelectOfAPlainListKeepsWhatPagingReads: a plain list whose Items
// filters its rows (offset paging counts them) has no page around them.
func TestSelectOfAPlainListKeepsWhatPagingReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t, keepList(t, "list", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "[.[] | select(.live)]"}))
	e.fake.handlers["list"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"data":{"list":[{"id":"i1","live":true},{"id":"i2","live":false}]}}`, nil
	}
	if r := e.run("", "list", "list", "--all", "--select", "id"); r.code != 2 || !strings.Contains(r.stderr, "--select must ask for live") {
		t.Errorf("--select id: exit %d %s", r.code, r.stderr)
	}
	if r := e.run("", "list", "list", "--all", "--select", "id live"); r.code != 0 || r.stdout != `{"id":"i1","live":true}`+"\n" {
		t.Errorf("--select id live: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
}

// TestAWholePageSelectionStillWorks: before v0.14.5 m.Select on such a
// paged command had to give the page's selection; those hooks still do.
func TestAWholePageSelectionStillWorks(t *testing.T) {
	t.Parallel()
	list := genList(t, keepSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 2
		c := m.Field("conn")
		if err := m.Select(c, "data { rows { id } more { next } }"); err != nil {
			return err
		}
		return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".data.more.next", Items: ".data.rows"})
	}))
	e := newEnv(t, list)
	e.fake.handlers["conn"] = keepServer
	if r := e.run("", "conn", "list", "--all"); r.code != 0 || r.stdout != "{\"id\":\"i1\"}\n{\"id\":\"i2\"}\n{\"id\":\"i3\"}\n{\"id\":\"i4\"}\n" {
		t.Errorf("exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	// Without the next cursor the list ended after one page, exit 0.
	if r := e.run("", "conn", "list", "--all", "--select", "data { rows { id } }"); r.code != 2 || !strings.Contains(r.stderr, "data.more.next") {
		t.Errorf("--select without the cursor: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
}
