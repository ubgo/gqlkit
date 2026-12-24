package commandgen

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pageAnswers are the answers a paged field may have: the page's fields
// beside the style's own, the jq that gives its orders, and whether a style
// alone finds them.
var pageAnswers = []struct {
	name, fields, items string
	alone               bool
}{
	{"one list", "orders: [Order!]! total: Int", ".orders", true},
	{"one list, beside an object", "orders: [Order!]! meta: Meta", ".orders", true},
	{"another list first", "warnings: [Warning!]! orders: [Order!]!", ".orders", false},
	{"another list last", "orders: [Order!]! warnings: [Warning!]!", ".orders", false},
	{"a list of texts first", "tags: [String!]! orders: [Order!]!", ".orders", false},
	{"a list of texts last", "orders: [Order!]! tags: [String!]!", ".orders", false},
	{"the items in an object", "warnings: [Warning!]! data: Data!", ".data.orders", false},
	{"another list in an object", "orders: [Order!]! facets: Facets", ".orders", false},
	{"edges", "edges: [Edge!]! total: Int", "[.edges[].node]", true},
	{"nodes and edges", "nodes: [Order!]! edges: [Edge!]!", ".nodes", false},
	{"edges and nodes", "edges: [Edge!]! nodes: [Order!]!", ".nodes", false},
	{"edges and another list", "warnings: [Warning!]! edges: [Edge!]!", "[.edges[].node]", false},
}

const pageAnswerTypes = `
type Order { id: ID! code: String }
type Warning { code: String! }
type Meta { took: Int }
type Data { orders: [Order!]! }
type Facets { colors: [Warning!]! }
type Edge { cursor: String! node: Order! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
`

// pageStyleParts are the arguments and the answer's own fields of a style.
var pageStyleParts = map[string][2]string{
	commandspec.PagingRelay:  {"first: Int, after: String", "pageInfo: PageInfo!"},
	commandspec.PagingCursor: {"limit: Int, cursor: String", "nextCursor: String"},
	commandspec.PagingOffset: {"limit: Int, offset: Int", ""},
}

// TestAStyleAloneNeverGuessesTheItems (blind test 8, J15, J16): every style ×
// every answer above × what a hook says of the output, with the style alone,
// with Items named, and as the hint says. A style alone pages only an answer
// with one list; the summary's hint is a line that generates as printed and
// reads the orders, or it names every list to choose from.
func TestAStyleAloneNeverGuessesTheItems(t *testing.T) {
	t.Parallel()
	type edit = func(m *Model) error
	hooks := map[string]func(items string) edit{
		"no hook": func(string) edit { return func(*Model) error { return nil } },
		"rows and columns": func(items string) edit {
			return func(m *Model) error {
				m.Field("orders").Output = &commandspec.CommandOutput{From: items, Columns: commandspec.Columns("id", "CODE=.code")}
				return nil
			}
		},
	}
	hint := regexp.MustCompile(`PagingSpec\{(.*)\}\)$`)
	for style, parts := range pageStyleParts {
		for _, tc := range pageAnswers {
			relay := style == commandspec.PagingRelay
			if relay && !strings.Contains(tc.items, "node") {
				continue // its items are the nodes, by name
			}
			schema := fmt.Sprintf("%s\ntype Page { %s %s }\ntype Query { orders(%s): Page! }", pageAnswerTypes, tc.fields, parts[1], parts[0])
			for hookName, hookOf := range hooks {
				at := fmt.Sprintf("%s, %s, %s", style, tc.name, hookName)
				hook := hookOf(tc.items)
				page := func(spec commandspec.PagingSpec) (*Result, error) {
					return genWith(t, schema, Config{}, Hook(func(m *Model) error {
						if err := hook(m); err != nil {
							return err
						}
						return m.Page(m.Field("orders"), spec)
					}))
				}
				readsOrders := func(what string, res *Result, err error) {
					t.Helper()
					if err != nil {
						t.Errorf("%s: %s: %v", at, what, err)
						return
					}
					c := res.Model.Field("orders")
					if c.Paging.Items != tc.items || !strings.Contains(c.Document, "id code") {
						t.Errorf("%s: %s: the items are %s of %s, want %s", at, what, c.Paging.Items, c.Document, tc.items)
					}
				}

				// The style alone.
				res, err := page(commandspec.PagingSpec{Style: style})
				switch {
				case relay || tc.alone && tc.name != "edges":
					readsOrders("the style alone", res, err)
				case !tc.alone:
					if err == nil || !strings.Contains(err.Error(), "more than one list") || !strings.Contains(err.Error(), "Items") {
						t.Errorf("%s: the style alone was taken, or the error does not name Items: %v", at, err)
					}
				}

				// The hint.
				res, err = genWith(t, schema, Config{}, Hook(hook))
				if err != nil {
					t.Fatalf("%s: %v", at, err)
				}
				i := slices.IndexFunc(res.Summary.Hints, func(h SummaryHint) bool { return h.Kind == HintPaging })
				if i < 0 {
					t.Errorf("%s: no paging hint", at)
					continue
				}
				text := res.Summary.Hints[i].Text
				line := hint.FindStringSubmatch(text)
				if line == nil {
					if tc.alone || hookName != "no hook" || !strings.Contains(text, "more than one list") || !strings.Contains(text, "."+strings.Trim(strings.Split(strings.Trim(tc.items, "[]."), "[")[0], ".")) {
						t.Errorf("%s: the hint gives no line: %s", at, text)
					}
					continue
				}
				res, err = page(pagingSpec(line[1]))
				readsOrders("the hint "+line[0], res, err)
			}
		}
	}
}

// TestAHintPagesTheRows (blind test 8, J16): the hint and the error of an
// answer with several lists put none of them in a line to paste but the
// likeliest, whatever the order, and name them all; where none stands out
// they say so and give no Items.
func TestAHintPagesTheRows(t *testing.T) {
	t.Parallel()
	types := `type Order { id: ID! code: String } type User { id: ID! } type Bare { code: String! } type Edge { cursor: String! node: Order! }
type Conn { edges: [Edge!]! took: Int } type Data { orders: [Order!]! } type PageInfo { hasNextPage: Boolean! endCursor: String }`
	for _, tc := range []struct{ op, items, lists string }{
		{"ordersCur", ".orders", "facets: [Bare!]!; orders: [Order!]!"},
		{"listOrders", ".orders", "users: [User!]!; orders: [Order!]!"},
		{"search", ".items", "users: [User!]!; items: [Order!]!"},
		{"search", ".nodes", "users: [User!]!; nodes: [Order!]!; edges: [Edge!]!"},
		{"search", "[.edges[].node]", "users: [User!]!; edges: [Edge!]!"},
		{"search", "[.found.edges[].node]", "users: [User!]!; found: Conn!"},
		{"search", ".data.orders", "warnings: [Bare!]!; data: Data!"},
		{"search", ".hits", "errors: [User!]!; hits: [Order!]!; tags: [String!]!"},
		{"search", ".hits", "facets: [Bare!]!; hits: [Order!]!"},
		{"names", ".names", "warnings: [Bare!]!; names: [String!]!"},
		{"warnings", ".warnings", "warnings: [User!]!; errors: [Bare!]!"},
		{"search", "", "users: [User!]!; hits: [Order!]!"},
		{"search", "", "tags: [String!]!; hits: [Bare!]!"},
		{"search", "", "items: [String!]!; hits: [Order!]!"},
		{"ordersAndUsers", "", "users: [User!]!; orders: [Order!]!"},
	} {
		fields := strings.Split(tc.lists, "; ")
		for style, parts := range pageStyleParts {
			for _, turned := range []bool{false, true} {
				if turned {
					slices.Reverse(fields)
				}
				if style == commandspec.PagingRelay {
					continue // its items are the nodes, by name
				}
				at := fmt.Sprintf("%s, %s, %v", style, tc.op, fields)
				schema := fmt.Sprintf("%s\ntype Page { %s %s }\ntype Query { %s(%s): Page! }", types, strings.Join(fields, " "), parts[1], tc.op, parts[0])
				res, err := genWith(t, schema, Config{})
				if err != nil {
					t.Fatalf("%s: %v", at, err)
				}
				i := slices.IndexFunc(res.Summary.Hints, func(h SummaryHint) bool { return h.Kind == HintPaging })
				if i < 0 {
					t.Fatalf("%s: no paging hint", at)
				}
				_, err = genWith(t, schema, Config{}, Hook(func(m *Model) error {
					return m.Page(m.Field(tc.op), commandspec.PagingSpec{Style: style})
				}))
				if err == nil {
					t.Fatalf("%s: the style alone was taken", at)
				}
				for what, text := range map[string]string{"hint": res.Summary.Hints[i].Text, "error": err.Error()} {
					want := fmt.Sprintf("Items: %q", tc.items)
					if tc.items == "" && strings.Contains(text, "Items: ") || tc.items != "" && !strings.Contains(text, want) {
						t.Errorf("%s: the %s names other items than %q: %s", at, what, tc.items, text)
					}
					if strings.Contains(tc.items, "node") {
						continue // a connection's items are known, not picked
					}
					for _, f := range fields {
						if name, _, _ := strings.Cut(f, ":"); !strings.Contains(text, "."+name) {
							t.Errorf("%s: the %s does not name .%s: %s", at, what, name, text)
						}
					}
				}
			}
		}
	}
}

// TestItemsSayWhichRowsToCount (blind test 8, J22): where only the rows of a
// page say whether more follow, Items comes from one list of the answer; a
// style whose answer says so itself takes any.
func TestItemsSayWhichRowsToCount(t *testing.T) {
	t.Parallel()
	schema := `
type Row { id: ID! live: Boolean! tags: [String!]! }
type Group { name: String rows: [Row!]! }
type Page { rows: [Row!]! more: [Row!]! groups: [Group!]! next: String hasMore: Boolean pages: Int }
type Query { list(limit: Int, offset: Int, page: Int, after: String): Page! }`
	styles := map[string]commandspec.PagingSpec{
		"offset":              {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"},
		"page":                {Style: commandspec.PagingPage, Limit: "limit", Page: "page"},
		"page with HasNext":   {Style: commandspec.PagingPage, Limit: "limit", Page: "page", HasNext: ".hasMore"},
		"page with the total": {Style: commandspec.PagingPage, Limit: "limit", Page: "page", TotalPages: ".pages"},
		"cursor":              {Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: ".next"},
	}
	for items, refused := range map[string]string{
		".rows": "", "[.rows[] | select(.live)]": "", ".rows | map(select(.live))": "", "[.rows[] | {id, tag: (.tags | join(\",\"))}]": "",
		"[.rows[] | select(any(.tags[]; . == \"a\"))]": "", ".rows[:1]": "", ".groups[0].rows": "",
		"[.rows[], .more[]]":                  "reads .rows and .more",
		"[.groups[].rows[]]":                  "gives more or fewer items by the length of .groups[].rows too",
		"[.groups[0].rows[] | select(.live)]": "does not say which list",
		// Lists joined to the rows, which add items or do not, whatever a test drops.
		". as $p | [.rows[] | . + {more: $p.more}]":                    "",
		"[.groups[] | {name, n: (.rows | length)}]":                    "",
		"[.groups[] | {name, first: first(.rows[]).id}]":               "",
		"[.groups[] | {day: (.name | fromdate), n: (.rows | length)}]": "",
		"[.rows[]] + .more": "gives more or fewer items by the length of .more too",
		"[.groups[] | if .name == \"a\" then . elif .name == \"b\" then .rows[] else . end]": "gives more or fewer items by the length of .groups[].rows too",
		"[.groups[] | .rows | map(select(.live))[] | {id}]":                                  "gives more or fewer items by the length of .groups[].rows too",
		"[.groups[] | [.rows[:9][] | {id}]] | flatten":                                       "gives more or fewer items by the length of .groups[].rows too",
		"[.groups[] | .name as $n | .rows[] | {id, n: ($n | ltrimstr(\"x\") | tonumber)}]":   "gives more or fewer items by the length of .groups[].rows too",
		".groups[0].rows | unique_by(.id)":                                                   "does not say which list",
		"[.. | objects | select(.live)]":                                                     "does not say which list",
	} {
		for name, spec := range styles {
			spec.Items = items
			_, err := genWith(t, schema, Config{}, Hook(func(m *Model) error { return m.Page(m.Field("list"), spec) }))
			if name == "cursor" || strings.Contains(name, "with") || refused == "" {
				if err != nil {
					t.Errorf("%s, %s: %v", name, items, err)
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), "Paging.Items: "+items+" "+refused) {
				t.Errorf("%s, %s: %v, want it refused: %s", name, items, err, refused)
			}
		}
	}
}
