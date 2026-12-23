package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

const pagingSDL = `
type Thing { id: ID! name: String }
type Edge { node: Thing! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type ThingConnection { nodes: [Thing!]! pageInfo: PageInfo! }
type ThingEdges { edges: [Edge!]! pageInfo: PageInfo! }
type ThingCursorPage { items: [Thing!]! next: String }
type ThingNumberPage { rows: [Thing!]! totalPages: Int! }
type ThingZeroPage { rows: [Thing!]! totalPages: Int! }
type ThingMorePage { rows: [Thing!]! hasMore: Boolean! }
input Pagination { limit: Int offset: Int }
type Query {
  nodes(first: Int, after: String): ThingConnection!
  edges(first: Int, after: String): ThingEdges!
  relay(first: Int, after: String): ThingEdges!
  cursor(limit: Int, cursor: String): ThingCursorPage!
  sizeless(cursor: String): ThingCursorPage!
  offset(limit: Int, offset: Int): [Thing!]!
  nested(pagination: Pagination): [Thing!]!
  required(limit: Int!, offset: Int!): [Thing!]!
  number(page: Int, perPage: Int): ThingNumberPage!
  zero(page: Int!, perPage: Int!): ThingZeroPage!
  more(page: Int, perPage: Int): ThingMorePage!
}`

// pagedOp is one paged field: its spec, its size flag ("" when the runner's
// --limit is that flag or there is none) and its position flag, whose value
// for "skip two items" at may depend on the page size.
type pagedOp struct {
	field    string
	spec     commandspec.PagingSpec
	sizeFlag string
	atFlag   string
	style    string
	required bool // the schema requires size and position
}

var pagedOps = []pagedOp{
	{"nodes", commandspec.PagingSpec{Style: commandspec.PagingRelay}, "--first", "--after", "cursor", false},
	{"edges", commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Next: ".pageInfo.endCursor", HasNext: ".pageInfo.hasNextPage", Items: "[.edges[].node]"}, "--first", "--after", "cursor", false},
	{"relay", commandspec.PagingSpec{Style: commandspec.PagingRelay}, "--first", "--after", "cursor", false},
	{"cursor", commandspec.PagingSpec{Style: commandspec.PagingCursor}, "", "--cursor", "cursor", false},
	{"sizeless", commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items"}, "", "--cursor", "cursor", false},
	{"offset", commandspec.PagingSpec{Style: commandspec.PagingOffset}, "", "--offset", "offset", false},
	{"nested", commandspec.PagingSpec{Style: commandspec.PagingOffset}, "", "--offset", "offset", false},
	{"required", commandspec.PagingSpec{Style: commandspec.PagingOffset}, "", "--offset", "offset", true},
	{"number", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: ".totalPages", Items: ".rows"}, "--per-page", "--page", "page", false},
	{"zero", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: ".totalPages", Items: ".rows", Start: commandspec.Ptr(0)}, "--per-page", "--page", "page", true},
	{"more", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".hasMore", Items: ".rows"}, "--per-page", "--page", "page", false},
}

// matrixPageSize is List.Paging.PageSize in the paging matrix; it differs
// from what the model server gives when it is not told (serverPage).
const matrixPageSize = 4

// pagingCase is one run of the paging matrix.
type pagingCase struct {
	op                pagedOp
	max, total, limit int
	size              int  // the size flag's value, 0: not given
	at                bool // start after two items, or on the second page
	all               bool
	out               string
}

// want is the numbers of the items the run must print, worked out from the
// request alone and not from how the runner pages.
func (c pagingCase) want() []int {
	unsaid := serverPage // the page the server gives, by default
	if c.op.required {
		unsaid = matrixPageSize
	}
	capped := func(n int) int {
		if c.max > 0 {
			n = min(n, c.max)
		}
		return n
	}
	if c.op.required {
		unsaid = capped(unsaid)
	}
	page := unsaid
	switch {
	case c.size > 0:
		page = c.size
	case c.at && c.op.style == "page":
		// Page 2 is the page the API gives when it is asked for alone.
	case c.all, c.limit > 0:
		// --limit N pages as --all --limit N does: pages of the list's
		// size, none bigger than N.
		page = capped(matrixPageSize)
		if c.limit > 0 {
			page = min(page, c.limit)
		}
	}
	from := 0
	if c.at {
		from = 2
		if c.op.style == "page" {
			from = page
		}
	}
	count := page
	switch {
	case c.limit > 0:
		count = c.limit
	case c.all:
		count = c.total
	}
	out := []int{}
	for i := from; i < min(from+count, c.total); i++ {
		out = append(out, i+1)
	}
	return out
}

func (c pagingCase) args() []string {
	out := []string{c.op.field}
	if c.size > 0 {
		out = append(out, c.op.sizeFlag, strconv.Itoa(c.size))
	}
	if c.at {
		at := map[string]string{"cursor": "cursor-2", "offset": "2", "page": strconv.Itoa(c.op.spec.FirstPage() + 1)}[c.op.style]
		out = append(out, c.op.atFlag, at)
	}
	if c.all {
		out = append(out, "--all")
	}
	if c.limit > 0 {
		out = append(out, "--limit", strconv.Itoa(c.limit))
	}
	if c.out == "jq" {
		return append(out, "--jq", ".. | objects | .id // empty")
	}
	return append(out, "-o", c.out)
}

// printedIDs reads the items' numbers back from an output.
func printedIDs(t *testing.T, format, stdout string) []int {
	t.Helper()
	ids := []int{}
	add := func(s string) {
		n, err := strconv.Atoi(strings.TrimPrefix(s, "id-"))
		if err != nil {
			t.Fatalf("no id in %q", s)
		}
		ids = append(ids, n)
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			add(x) // --jq prints the ids alone
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			if id, ok := x["id"].(string); ok {
				add(id)
				return
			}
			for _, k := range []string{"nodes", "edges", "node", "items", "rows"} {
				if y, ok := x[k]; ok {
					walk(y)
				}
			}
		}
	}
	switch format {
	case "table":
		for _, line := range strings.Split(strings.TrimSpace(stdout), "\n")[1:] {
			add(strings.Fields(line)[0])
		}
	case "yaml":
		var v any
		if err := yaml.Unmarshal([]byte(stdout), &v); err != nil {
			t.Fatal(err)
		}
		walk(v)
	default:
		for dec := json.NewDecoder(strings.NewReader(stdout)); ; {
			var v any
			if err := dec.Decode(&v); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%v in %q", err, stdout)
			}
			walk(v)
		}
	}
	return ids
}

// runModel mounts a list on a bare root whose Send is the model server.
func runModel(t testing.TB, l *commandspec.List, s *modelServer, args ...string) result {
	t.Helper()
	return runModelApp(t, l, s, nil, nil, args...)
}

// runModelApp is runModel with the app's handlers and hooks (setup) and its
// options (change).
func runModelApp(t testing.TB, l *commandspec.List, s *modelServer, setup func(*App), change func(*Options), args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	opts := Options{Send: s.send, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{}}
	if change != nil {
		change(&opts)
	}
	a, err := Mount(&cobra.Command{Use: "acme"}, l, opts)
	if err != nil {
		t.Fatalf("Mount: %v", err)
	}
	if setup != nil {
		setup(a)
	}
	return result{code: a.Run(args), stdout: out.String(), stderr: errOut.String()}
}

// valueOf is an Options.Value that answers from a map.
func valueOf(values map[string]string) ValueFunc {
	return func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
		v, ok := values[name]
		return v, ok, nil
	}
}

func modelSchema(t testing.TB, sdl string) *ast.Schema {
	t.Helper()
	schema, err := gqlparser.LoadSchema(&ast.Source{Input: sdl})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// TestPagingMatrix runs every paging style with every mix of page size,
// position, --all, --limit, server maximum, number of items and output, and
// compares the items printed with the ones asked for.
func TestPagingMatrix(t *testing.T) {
	matrix(t)
	t.Parallel()
	schema := modelSchema(t, pagingSDL)
	outs := []string{"json", "table", "yaml", "jq"}
	for _, op := range pagedOps {
		t.Run(op.field, func(t *testing.T) {
			t.Parallel()
			runs := 0
			for _, most := range []int{0, 2} {
				spec := op.spec
				spec.Max = most
				list := genListWith(t, pagingSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name, m.Paging.PageSize = "acme", matrixPageSize
					return m.Edit(op.field, func(c *commandspec.Command) error { return m.Page(c, spec) })
				}))
				sizes := []int{0}
				if op.sizeFlag != "" {
					sizes = []int{0, 1, 2}
				}
				for _, total := range []int{0, 1, 2, 3, 4, 5, 9} {
					for _, limit := range []int{0, 1, 2, 3, 6, 20} {
						for _, size := range sizes {
							for _, at := range []bool{false, true} {
								for _, all := range []bool{false, true} {
									// The format does not change the paging; going
									// round them covers each with every other.
									out := outs[runs%len(outs)]
									runs++
									c := pagingCase{op: op, max: most, total: total, limit: limit, size: size, at: at, all: all, out: out}
									if op.field == "sizeless" && most > 0 {
										continue // no size to cap
									}
									s := &modelServer{schema: schema, total: total, cap: most}
									if !op.required && most > 0 && size == 0 && (limit == 0 && !all || at && op.style == "page") {
										s.cap = 0 // the server's own default page
									}
									r := runModel(t, decodeList(t, list), s, c.args()...)
									if len(s.refused) > 0 || r.code != 0 {
										t.Errorf("%v (max %d, %d items): exit %d %s %v", c.args(), most, total, r.code, r.stderr, s.refused)
										continue
									}
									if got, want := printedIDs(t, out, r.stdout), c.want(); !slices.Equal(got, want) {
										t.Errorf("%v (max %d, %d items): printed %v, want %v", c.args(), most, total, got, want)
									}
								}
							}
						}
					}
				}
			}
		})
	}
}

// TestPartialPages: a page with data and errors keeps its items, the run
// goes on, and it ends with exit 11, streamed or collected; an error with
// no data on a later page fails the run.
func TestPartialPages(t *testing.T) {
	t.Parallel()
	schema := modelSchema(t, pagingSDL)
	for _, op := range pagedOps {
		list := genListWith(t, pagingSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name, m.Paging.PageSize = "acme", matrixPageSize
			return m.Edit(op.field, func(c *commandspec.Command) error { return m.Page(c, op.spec) })
		}))
		for _, out := range []string{"json", "table"} {
			for bad := 1; bad <= 3; bad++ {
				for _, partial := range []bool{true, false} {
					s := &modelServer{schema: schema, total: 9}
					s.fail = func(n int, _ Request, ok *Response) (*Response, error) {
						if n != bad {
							return ok, nil
						}
						broken := &Response{Errors: []GraphQLError{{Message: "one name is missing"}}}
						if partial {
							broken.Data = ok.Data
						}
						return broken, nil
					}
					r := runModel(t, decodeList(t, list), s, op.field, "--all", "-o", out)
					name := fmt.Sprintf("%s -o %s, page %d, partial %v", op.field, out, bad, partial)
					if partial {
						if ids := printedIDs(t, out, r.stdout); r.code != commandspec.ExitPartial || len(ids) != 9 {
							t.Errorf("%s: exit %d, items %v\n%s", name, r.code, ids, r.stderr)
						}
						continue
					}
					if r.code != commandspec.ExitAPIError || out == "table" && r.stdout != "" {
						t.Errorf("%s: exit %d, printed %q", name, r.code, r.stdout)
					}
				}
			}
		}
	}
}
