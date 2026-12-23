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

const nestedSDL = `
scalar JSON
type Line { id: ID! live: Boolean! kind: String! }
type Order { id: ID! live: Boolean! raw: JSON lines: [Line!]! box: Box! }
type Box { lines: [Line!]! }
type Page { orders: [Order!]! more: [Line!]! }
type Query {
  off(limit: Int, offset: Int): Page!
  num(page: Int, size: Int): Page!
  offs(limit: Int, offset: Int): [Order!]!
  nums(page: Int, size: Int): [Order!]!
}`

// innerShapes give the items of the lists inside a list (O is that list,
// .orders of a page or the answer itself): nested, rebuilt, flattened, joined
// and grouped. A page may hold n orders or n lines, and nothing says which.
var innerShapes = []string{
	"[O[].lines[]]", "[O[].lines[] | {id}]", "[O[].box.lines[] | {id}]", "[O[] | .lines[] | {id}]", "[O[] as $o | $o.lines[] | {id, order: $o.id}]",
	"[O[] | {id: .lines[].id}]", "[O[] | .lines[] | select(.live) | {id}]", "[O[] | select(.live) | .lines[] | {id}]",
	"[O[].lines] | add", "O | map(.lines) | add", "O | map(.lines) | flatten", "[O[].lines] | flatten(1) | map({id})", "O | map(.lines[] | {id})",
	"O | map({lines}) | map(.lines[]) | map({id})", "[O[] | [.lines[] | {id}]] | add", "[O[] | [.lines[] | {id}] | .[]]",
	". as $p | reduce ($p | O[]) as $o ([]; . + $o.lines)", ". as $p | reduce ($p | O[]) as $o ([]; . + ($o.lines | map({id})))", "[foreach O[] as $o (null; $o.lines; .[] | {id})]",
	"[O[].lines[]] | group_by(.kind) | map(.[0])", "[O[].lines[]] | unique_by(.id) | map({id})", "[limit(50; O[].lines[] | {id})]", "[O[].lines[] | {id}][:50]",
	"[O[] | if .live then .lines[] else empty end | {id}]", "[O[] | if .live then empty else .lines[] end | {id}]", "[O[] | .lines + .box.lines | .[] | {id}]",
	"[def lines: .lines[]; O[] | lines | {id}]", "[O[] | (.lines[], .) | {id}]", "[O[] | .lines | to_entries[] | {id: .value.id}]", "[O[] | .raw[] | {id}]",
}

// outerShapes read the inner lists too, and give one item an order.
var outerShapes = []string{
	"O", "[O[] | {id, lines}]", "[O[] | {id, lines: [.lines[] | {id}]}]", "O | map({id, n: (.lines | length)})", "[O[] | . + {kinds: (.lines | map(.kind) | join(\",\"))}]",
	"[O[] | select(any(.lines[]; .live))]", "[O[] | {id, first: .lines[0].id}]", "[O[] | {id, all: ([.lines[].id] | add)}]", "O | map(select(.lines | length > 0) | {id})", "O | group_by(.id) | map(.[0] | {id, lines})",
}

// TestItemsFromListsInAListEndNoRun (blind test 8, J22): items from a list
// inside each row × the rows or the inner items being what a page holds n of
// × offset and numbered pages × the list in an object or the answer itself. A
// run prints what the whole server holds, or the generator refuses.
func TestItemsFromListsInAListEndNoRun(t *testing.T) {
	matrix(t)
	t.Parallel()
	for i, shape := range append(slices.Clone(innerShapes), outerShapes...) {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			for _, field := range []string{"off", "num", "offs", "nums"} {
				at := ".orders"
				if strings.HasSuffix(field, "s") {
					at = "."
				}
				items := strings.ReplaceAll(shape, "O", at)
				items = strings.ReplaceAll(items, "..[]", ".[]")
				spec := commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: items}
				if strings.HasPrefix(field, "num") {
					spec = commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "size", Page: "page", Items: items}
				}
				res, err := buildWith(t, nestedSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name, m.Paging.PageSize = "acme", 2
					c := m.Field(field)
					if err := do(m.Rename(field, "list"), m.Page(c, spec)); err != nil {
						return err
					}
					sel := " id live raw lines { id live kind } box { lines { id live kind } } "
					if at == ".orders" {
						sel = " orders {" + sel + "} more { id } "
					}
					c.Document = c.Document[:strings.LastIndex(c.Document, ") {")+3] + sel + "} }"
					c.SelectPlaceholder, c.Output = "", nil
					return nil
				}))
				inner := i < len(innerShapes)
				if err != nil {
					if !inner || !strings.Contains(err.Error(), "Paging.Items") {
						t.Errorf("%s %s: %v", field, items, err)
					}
					continue
				}
				for _, byLine := range []bool{false, true} {
					if byLine && !inner {
						continue // its items are the orders
					}
					checkNested(t, listJSON(t, res.Model.List), field, items, byLine)
				}
			}
		})
	}
}

// checkNested runs --all against a server of three orders with three lines
// each, whose pages hold two orders, or with byLine two lines.
func checkNested(t *testing.T, list []byte, field, items string, byLine bool) {
	t.Helper()
	const each, orders = 3, 3
	page := func(from, n int) any {
		out := []any{}
		for o := range orders {
			lines := []any{}
			for l := range each {
				at := o
				if byLine {
					at = o*each + l
				}
				if at >= from && at < from+n {
					lines = append(lines, map[string]any{"id": fmt.Sprintf("l%d", o*each+l), "live": l != 0, "kind": fmt.Sprint(o, l)})
				}
			}
			if len(lines) > 0 {
				out = append(out, map[string]any{"id": fmt.Sprintf("o%d", o), "live": o != 0, "raw": lines, "lines": lines, "box": map[string]any{"lines": lines}})
			}
		}
		if strings.HasSuffix(field, "s") {
			return out
		}
		return map[string]any{"orders": out, "more": []any{}}
	}
	e := newEnv(t, list)
	e.fake.handlers[field] = func(r gqlReq) (int, string, map[string]string) {
		from, _ := r.Variables["offset"].(float64)
		if n, ok := r.Variables["page"].(float64); ok {
			from = (n - 1) * 2
		}
		b, _ := json.Marshal(map[string]any{"data": map[string]any{field: page(int(from), 2)}})
		return 200, string(b), nil
	}
	r := e.run("", "list", "--all", "--jq", "[.[].id]")
	all, _, err := jqx.One("("+items+") | map(.id)", page(0, orders*each), nil)
	if err != nil {
		t.Fatalf("%s: %v", items, err)
	}
	want, _ := json.Marshal(all)
	if r.code != 0 || strings.Join(strings.Fields(r.stdout), "") != string(want) {
		t.Errorf("%s %s, a page of two lines %v: exit %d %s, want %s %s", field, items, byLine, r.code, strings.TrimSpace(r.stdout), want, r.stderr)
	}
}
