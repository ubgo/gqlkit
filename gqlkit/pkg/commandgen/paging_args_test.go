package commandgen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pagePlaces are the places an argument with a paging style's name can be:
// the operation's own (first), a field of one of its objects, a field of an
// object in one. NN is the operation's number, FIELD the field.
var pagePlaces = []struct {
	arg, types, path string
	depth            int
}{
	{"FIELD", "", "NAME", 0},
	{"filter: FilterNN", "input FilterNN { FIELD text: String }", "filter.NAME", 1},
	{"page: PageNN", "input PageNN { FIELD text: String }", "page.NAME", 1},
	{"opts: OptsNN", "input OptsNN { deep: DeepNN } input DeepNN { FIELD text: String }", "opts.deep.NAME", 2},
}

// placed is one place an operation has the argument at, and whether its type
// there can carry the part of the page.
type placed struct {
	place int
	fits  bool
}

// placings are every order of every set of places, each of a type that fits
// and of one that does not.
func placings(have []placed) [][]placed {
	out := [][]placed{slices.Clone(have)}
	for i := range pagePlaces {
		if slices.ContainsFunc(have, func(p placed) bool { return p.place == i }) {
			continue
		}
		for _, fits := range []bool{true, false} {
			out = append(out, placings(append(slices.Clone(have), placed{i, fits}))...)
		}
	}
	return out
}

// TestAStyleAloneFillsTheOperationsOwnArgument (blind test 9, K59): every
// style × each part of its page × every order of every set of places an
// argument of that name is at × types that can carry the part and that
// cannot, filled by the app or not. The argument in the fewest objects is
// filled, whatever the order; two of one depth are refused by name, in the
// error and in the hint, whose line generates once the right one is put in;
// one whose type cannot carry the part is passed over.
func TestAStyleAloneFillsTheOperationsOwnArgument(t *testing.T) {
	t.Parallel()
	const answers = ` type T { id: ID! } type Conn { nodes: [T!]! pageInfo: Info! } type Info { hasNextPage: Boolean! endCursor: String }
type Cur { items: [T!]! next: String } scalar DateTime enum Color { RED }`
	for _, p := range []struct{ style, part, answer, name, typ, other string }{
		{commandspec.PagingRelay, "Limit", "Conn!", "first", "Int", "after: String"},
		{commandspec.PagingRelay, "Cursor", "Conn!", "after", "String", "first: Int"},
		{commandspec.PagingCursor, "Limit", "Cur!", "limit", "Int", "cursor: String"},
		{commandspec.PagingCursor, "Cursor", "Cur!", "cursor", "ID", "limit: Int"},
		{commandspec.PagingOffset, "Limit", "[T!]!", "limit", "Int", "offset: Int"},
		{commandspec.PagingOffset, "Offset", "[T!]!", "offset", "Int", "limit: Int"},
	} {
		t.Run(p.style+" "+p.part, func(t *testing.T) {
			t.Parallel()
			bad := []string{"Color", "Boolean", "[Int!]"}
			if p.typ == "Int" {
				bad = append(bad, "DateTime", "String")
			}
			var fields, types []string
			var want [][]string
			for _, places := range placings(nil) {
				var fit []placed
				args, inputs, n := []string{p.other}, "", len(want)
				for i, at := range places {
					typ := p.typ
					if at.fits {
						fit = append(fit, at)
					} else {
						typ = bad[(n+i)%len(bad)]
					}
					r := strings.NewReplacer("FIELD", p.name+": "+typ, "NN", fmt.Sprint(n))
					args = append(args, r.Replace(pagePlaces[at.place].arg))
					inputs += " " + r.Replace(pagePlaces[at.place].types)
				}
				if len(fit) == 0 {
					continue // TestEveryHintFitsItsTypes
				}
				types = append(types, inputs)
				least := slices.MinFunc(fit, func(a, b placed) int { return pagePlaces[a.place].depth - pagePlaces[b.place].depth })
				var names []string
				for _, at := range fit {
					if pagePlaces[at.place].depth == pagePlaces[least.place].depth {
						names = append(names, strings.ReplaceAll(pagePlaces[at.place].path, "NAME", p.name))
					}
				}
				fields, want = append(fields, fmt.Sprintf("q%d(%s): %s", n, strings.Join(args, ", "), p.answer)), append(want, names)
			}
			if len(want) < 500 {
				t.Fatalf("only %d operations", len(want))
			}
			cfg := Config{InputObjects: InputObjects{Prefix: true, Flatten: commandspec.Ptr(2)}, Scalars: map[string]string{"DateTime": commandspec.ArgTime}}
			filled := func(c *commandspec.Command) string {
				return map[string]string{"Limit": c.Paging.Limit, "Cursor": c.Paging.Cursor, "Offset": c.Paging.Offset}[p.part]
			}
			// Some operations at a time: a schema of them all takes its time.
			const some = 60
			hinted := 0
			for from := 0; from < len(want); from += some {
				to := min(from+some, len(want))
				sdl := "type Query { " + strings.Join(fields[from:to], "\n") + " }\n" + strings.Join(types[from:to], "\n") + answers
				for _, fill := range []bool{false, true} {
					_, err := genWith(t, sdl, cfg, Hook(func(m *Model) error {
						for i := from; i < to; i++ {
							names := want[i]
							c := m.Field(fmt.Sprintf("q%d", i))
							at := fmt.Sprintf("filled %v: %s", fill, fields[i])
							if fill {
								if err := m.Fill(c, names[0], "v"); err != nil {
									return err
								}
							}
							err := m.Page(c, commandspec.PagingSpec{Style: p.style})
							switch {
							case len(names) == 1 && err != nil:
								t.Errorf("%s: %v", at, err)
							case len(names) == 1 && filled(c) != names[0]:
								t.Errorf("%s: %s is filled, want %s", at, filled(c), names[0])
							case len(names) == 2 && (err == nil || !strings.Contains(err.Error(), strings.Join(names, " or ")) || !strings.Contains(err.Error(), "and the right "+p.part)):
								t.Errorf("%s: the error does not name both of %v: %v", at, names, err)
							}
						}
						return nil
					}))
					if err != nil {
						t.Fatal(err)
					}
				}
				// The hints name the same.
				res, err := genWith(t, sdl, cfg)
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range res.Summary.Hints {
					if h.Kind != HintPaging {
						continue
					}
					var i int
					_, says, _ := strings.Cut(h.Text, ": ")
					if _, err := fmt.Sscanf(cmp.Or(says, h.Text), "q%d looks like ", &i); err != nil {
						t.Fatalf("a hint of another form: %s", h.Text)
					}
					hinted++
					if both := strings.Contains(h.Text, strings.Join(want[i], " or ")) && strings.Contains(h.Text, "and the right "+p.part); both != (len(want[i]) == 2) || !both && hintLine(h) == "" {
						t.Errorf("%s: want %v in the hint: %s", fields[i], want[i], h.Text)
					}
				}
			}
			if hinted < len(want)/2 {
				t.Errorf("only %d of %d have a hint", hinted, len(want))
			}
		})
	}
}

// TestANameWithADotIsAPlace (blind test 9, K59): of the names a hook gives a
// style, one with a dot is that field, before any other argument; within one
// object the order of the names decides.
func TestANameWithADotIsAPlace(t *testing.T) {
	t.Parallel()
	const sdl = `input Filter { limit: Int after: String } input Page { limit: Int after: String cursor: String }
type T { id: ID! } type Cur { items: [T!]! next: String }
type Query { things(limit: Int, filter: Filter, page: Page): Cur! }`
	for _, tc := range []struct {
		limit, cursor         []string
		wantLimit, wantCursor string
	}{
		{[]string{"limit"}, []string{"after", "page.after"}, "limit", "page.after"},
		{[]string{"limit", "page.limit"}, []string{"page.cursor", "after"}, "page.limit", "page.cursor"},
		{[]string{"limit"}, []string{"cursor", "after"}, "", ""}, // filter.after and page.cursor
	} {
		res, err := genWith(t, sdl, Config{}, Hook(func(m *Model) error {
			m.Paging.Cursor.Limit, m.Paging.Cursor.Cursor = tc.limit, tc.cursor
			return m.Page(m.Field("things"), commandspec.PagingSpec{Style: commandspec.PagingCursor})
		}))
		if tc.wantLimit == "" {
			if err == nil || !strings.Contains(err.Error(), "Cursor (page.cursor or filter.after)") || !strings.Contains(err.Error(), `Limit: "limit", Next: ".next", Items: ".items" and the right Cursor`) {
				t.Errorf("%v: %v", tc, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%v: %v", tc, err)
			continue
		}
		if p := res.Model.Field("things").Paging; p.Limit != tc.wantLimit || p.Cursor != tc.wantCursor {
			t.Errorf("%v: Limit %s, Cursor %s", tc, p.Limit, p.Cursor)
		}
	}
}

// TestAPagesPartsBelongTogether (blind test 9, K59): of two arguments of one
// depth, a style takes the one in the object that has the page's other part.
func TestAPagesPartsBelongTogether(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ filter, page, limit, offset string }{
		{"limit: Int", "limit: Int offset: Int", "page.limit", "page.offset"},
		{"offset: Int", "limit: Int offset: Int", "page.limit", "page.offset"},
		{"limit: Int offset: Int", "offset: Int", "filter.limit", "filter.offset"},
		{"limit: Int offset: Int", "limit: Int offset: Int", "", ""},
	} {
		for _, order := range []string{"filter: Filter, page: Page", "page: Page, filter: Filter"} {
			sdl := fmt.Sprintf("input Filter { %s text: String } input Page { %s } type T { id: ID! } type Query { things(%s): [T!]! }", tc.filter, tc.page, order)
			res, err := genWith(t, sdl, Config{}, Hook(func(m *Model) error {
				return m.Page(m.Field("things"), commandspec.PagingSpec{Style: commandspec.PagingOffset})
			}))
			if tc.limit == "" {
				if err == nil || !strings.Contains(err.Error(), "the right Limit and Offset") {
					t.Errorf("%v, %s: %v", tc, order, err)
				}
				continue
			}
			if err != nil {
				t.Errorf("%v, %s: %v", tc, order, err)
				continue
			}
			if p := res.Model.Field("things").Paging; p.Limit != tc.limit || p.Offset != tc.offset {
				t.Errorf("%v, %s: Limit %s, Offset %s", tc, order, p.Limit, p.Offset)
			}
		}
	}
}

// TestATimeIsNoPageSize (blind test 9, K59): a scalar Config.Scalars reads
// as a time, a date or a boolean carries no size and no offset, named by a
// hook or found by the style.
func TestATimeIsNoPageSize(t *testing.T) {
	t.Parallel()
	const sdl = `scalar At type T { id: ID! } type Query { sized(limit: At, offset: Int): [T!]! placed(limit: Int, offset: At): [T!]! }`
	for _, kind := range []string{commandspec.ArgTime, commandspec.ArgDate, commandspec.ArgBool, commandspec.ArgInt} {
		for op, part := range map[string]string{"sized": "Paging.Limit: argument limit is At, not a number", "placed": "Paging.Offset: argument offset is At, not a number"} {
			for _, spec := range []commandspec.PagingSpec{{Style: commandspec.PagingOffset}, {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}} {
				_, err := genWith(t, sdl, Config{Scalars: map[string]string{"At": kind}}, Hook(func(m *Model) error { return m.Page(m.Field(op), spec) }))
				if refused := err != nil && strings.Contains(err.Error(), part); refused != (kind != commandspec.ArgInt) {
					t.Errorf("%s, %s, %+v: %v", kind, op, spec, err)
				}
			}
		}
	}
}
