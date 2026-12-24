package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The findings of the second blind round of v2, by their numbers
// (REGRESSIONS.md tells each).

const besideSDL = `
enum State { RUNNING DONE }
enum Dir { ASC DESC }
type Query {
  jobs(filter: Filter, dir: Dir = ASC): Jobs!
  must(filter: Filter!): Jobs!
  loose(page: Loose): Jobs!
}
type Jobs { rows: [String!]! }
input Filter { ws: ID text: String state: State = RUNNING none: Int = null page: PageIn }
input PageIn { size: Int = 50 offset: Int = 0 }
input Loose { size: Int = 50 offset: Int note: String }
`

// P3: an object the app makes switches on the defaults of its other fields.
func TestDefaultsBesideWhatTheAppMakes(t *testing.T) {
	t.Parallel()
	page := func(field, at string) func(*Model) error {
		return func(m *Model) error {
			return m.Page(m.Field(field), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: at + ".size", Offset: at + ".offset", Items: "rows"})
		}
	}
	fill := func(m *Model) error { return m.Fill(m.Field("jobs"), "filter.ws", "WS") }
	state := func(m *Model) error { return m.Set(m.Field("jobs"), "filter.state", "DONE") }
	for name, tc := range map[string]struct {
		hook func(*Model) error
		want []string
	}{
		"a page":                     {page("jobs", "filter.page"), []string{"command jobs", "Paging.Limit", "filter.state", "RUNNING", "m.Set"}},
		"a fill":                     {fill, []string{`argument filter.ws: Fill("WS")`, "filter.state", "FillWhenGiven"}},
		"a Set":                      {func(m *Model) error { return m.Set(m.Field("jobs"), "filter.text", "x") }, []string{"argument filter.text: Set", "filter.state"}},
		"a Default":                  {arg("jobs", "filter.text", func(a *commandspec.Arg) { a.Default = "x" }), []string{"argument filter.text: Default", "filter.state"}},
		"a page, the field decided":  {both(page("jobs", "filter.page"), state), nil},
		"a fill, the field decided":  {both(fill, state), nil},
		"the hook takes the default": {both(fill, arg("jobs", "filter.state", func(a *commandspec.Arg) { a.Default = "RUNNING" })), nil},
		"a fill where it is given":   {func(m *Model) error { return m.FillWhenGiven(m.Field("jobs"), "filter.ws", "WS") }, nil},
		"an object that is required": {func(m *Model) error { return m.Fill(m.Field("must"), "filter.ws", "WS") }, nil},
		"a page beside no default":   {page("loose", "page"), nil},
		"a page in one of those":     {page("must", "filter.page"), nil},
	} {
		_, err := front(t, besideSDL, Config{InputObjects: InputObjects{Flatten: commandspec.Ptr(2)}}, Hook(tc.hook))
		if (err != nil) != (tc.want != nil) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v does not say %q", name, err, want)
			}
		}
	}
}

// P3, for an object a hook writes out: a field it does not name has its default.
func TestAWholeObjectNamesItsDefaults(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		field string
		value map[string]any
		want  string // "" where it generates
	}{
		"nothing named":    {"jobs", map[string]any{"ws": "x"}, "argument filter: Set makes the object filter where nobody gives it, and that switches on the schema's default of filter.state (RUNNING)"},
		"all of it":        {"jobs", map[string]any{"state": "DONE"}, ""},
		"an object inside": {"jobs", map[string]any{"state": "DONE", "page": map[string]any{"size": 5}}, "filter.page.offset (0)"},
		"a required one":   {"must", map[string]any{"ws": "x"}, ""},
	} {
		_, err := front(t, besideSDL, Config{InputObjects: InputObjects{Flatten: commandspec.Ptr(0)}}, Hook(func(m *Model) error { return m.Set(m.Field(tc.field), "filter", tc.value) }))
		if (err != nil) != (tc.want != "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v does not say %q", name, err, tc.want)
		}
	}
}

// P12: a default of the schema that the choices leave out would hold where
// nobody gives the argument.
func TestChoicesAndTheSchemasDefault(t *testing.T) {
	t.Parallel()
	choose := func(more func(a *commandspec.Arg)) func(*Model) error {
		return arg("jobs", "dir", func(a *commandspec.Arg) { a.Choices = []string{"DESC"}; more(a) })
	}
	_, err := front(t, besideSDL, Config{}, Hook(choose(func(*commandspec.Arg) {})))
	if err == nil || !strings.Contains(err.Error(), "argument dir: Choices leaves out ASC, the schema's default") || !strings.Contains(err.Error(), "Default") {
		t.Errorf("err = %v", err)
	}
	fill := func(m *Model) error { return m.Fill(m.Field("jobs"), "dir", "Dir") }
	_, err = front(t, besideSDL, Config{}, Hook(both(fill, choose(func(a *commandspec.Arg) { a.Flag = "dir" }))))
	if err == nil || !strings.Contains(err.Error(), "argument dir: Choices leaves out ASC, the schema's default, which holds where Fill(\"Dir\") has no value") {
		t.Errorf("beside a fill: %v", err)
	}
	for name, hook := range map[string]func(*Model) error{
		"with a Default":    choose(func(a *commandspec.Arg) { a.Default = "DESC" }),
		"with it in them":   arg("jobs", "dir", func(a *commandspec.Arg) { a.Choices = []string{"asc"} }),
		"with a fill":       both(fill, arg("jobs", "dir", func(a *commandspec.Arg) { a.Flag, a.Choices = "dir", []string{"ASC"} })),
		"without a default": arg("jobs", "filter.text", func(a *commandspec.Arg) { a.Choices = []string{"x"} }),
	} {
		if _, err := front(t, besideSDL, Config{}, Hook(hook)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
