package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const orderSDL = `
type Query {
  widgets(limit: Int, cursor: String, offset: Int, page: Int, name: String): Widgets
  gadgets(first: Int, after: String, name: String): Gadgets
  parts(limit: Int, offset: Int, name: String): [Item!]
  bolts(paging: Paging, name: String): Widgets
}
input Paging { limit: Int offset: Int }
type Item { id: ID name: String live: Boolean }
type Widgets { items: [Item] nextCursor: String }
type Gadgets { nodes: [Item] pageInfo: PageInfo }
type PageInfo { hasNextPage: Boolean endCursor: String }`

// orderStep is one thing a hook says.
type orderStep struct {
	name string
	do   func(m *Model, field string) error
}

// orderSteps are the helpers and settings that touch a paged command, with
// each of its arguments args. on is the argument a step says something
// about flags of, where the last word counts: two of them on one argument
// do not say the same in another order.
func orderSteps(page commandspec.PagingSpec, args []string) (helpers, others []orderStep, on map[string]string) {
	helpers = []orderStep{
		{"Page", func(m *Model, f string) error { return m.Page(m.Field(f), page) }},
		{"Select", func(m *Model, f string) error { return m.Select(m.Field(f), "id") }},
	}
	others = []orderStep{
		{"Rename", func(m *Model, f string) error { return m.Rename(f, "all things") }},
		{"MaxColumns", func(m *Model, _ string) error { m.Output.Table.MaxColumns = 2; return nil }},
		{"PageSize", func(m *Model, _ string) error { m.Paging.PageSize = 7; return nil }},
		{"Values", func(m *Model, _ string) error {
			m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr(""), Default: commandspec.Ptr("2")}}
			return nil
		}},
	}
	on = map[string]string{}
	set := func(name, arg string, f func(a *commandspec.Arg)) {
		others = append(others, orderStep{name + " " + arg, func(m *Model, field string) error { f(m.Field(field).Arg(arg)); return nil }})
	}
	for _, arg := range args {
		helpers = append(helpers, orderStep{"Fill " + arg, func(m *Model, f string) error { return m.Fill(m.Field(f), arg, "v") }})
		others = append(others, orderStep{"Positional " + arg, func(m *Model, f string) error { return m.Positional(m.Field(f), arg) }})
		set("Short", arg, func(a *commandspec.Arg) { a.Short = "x" })
		set("Flag", arg, func(a *commandspec.Arg) { a.Flag = "other" })
		set("Hidden", arg, func(a *commandspec.Arg) { a.HiddenFlag = true })
		for _, name := range []string{"Fill", "Positional", "Short", "Flag", "Hidden"} {
			on[name+" "+arg] = arg
		}
		set("Secret", arg, func(a *commandspec.Arg) { a.Secret = true })
		set("Required", arg, func(a *commandspec.Arg) { a.Required = true })
	}
	return helpers, others, on
}

// TestHookOrder runs each helper with every other thing a hook may say
// about a paged command, in both orders: the code, the pages and the
// summary are the same, and Page finds its arguments either way.
func TestHookOrder(t *testing.T) {
	t.Parallel()
	type spec = commandspec.PagingSpec
	for _, tc := range []struct {
		field string
		page  spec
		args  []string
	}{
		{"widgets", spec{Style: commandspec.PagingCursor}, []string{"limit", "cursor"}},
		{"widgets", spec{Style: commandspec.PagingOffset}, []string{"limit", "offset"}},
		{"widgets", spec{Style: commandspec.PagingPage, Limit: "limit", Page: "page", Items: ".items"}, []string{"limit", "page"}},
		{"gadgets", spec{Style: commandspec.PagingRelay}, []string{"first", "after"}},
		{"parts", spec{Style: commandspec.PagingOffset}, []string{"limit", "name"}},
		{"bolts", spec{Style: commandspec.PagingOffset}, []string{"paging.limit", "paging.offset"}},
	} {
		helpers, others, on := orderSteps(tc.page, tc.args)
		run := func(t *testing.T, steps ...orderStep) string {
			opts := []Option{Hook(named)}
			for _, s := range steps {
				opts = append(opts, Hook(func(m *Model) error { return s.do(m, tc.field) }))
			}
			res, err := gen(t, orderSDL, opts...)
			if err != nil {
				return "error: " + err.Error()
			}
			var b strings.Builder
			for _, name := range sortedKeys(res.Files) {
				b.Write(res.Files[name])
			}
			return b.String() + res.Summary.Text()
		}
		for i, a := range helpers {
			t.Run(fmt.Sprint(tc.field, " ", tc.page.Style, " ", a.name), func(t *testing.T) {
				t.Parallel()
				for _, b := range append(helpers[i+1:len(helpers):len(helpers)], others...) {
					if on[a.name] != "" && on[a.name] == on[b.name] {
						continue
					}
					ab, ba := run(t, a, b), run(t, b, a)
					if ab != ba {
						t.Errorf("%s then %s is not %s then %s:\n%.300s\n%.300s", a.name, b.name, b.name, a.name, ab, ba)
					}
					if a.name == "Page" && strings.HasPrefix(b.name, "Fill") && strings.HasPrefix(ba, "error") {
						t.Errorf("%s then Page: %s", b.name, ba)
					}
				}
			})
		}
	}
}
