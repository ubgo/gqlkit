package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const limitsSDL = `
enum Level { low Low HIGH }
type Query {
  find(page: PageIn, q: String): Found!
  deep(req: Req!): Found!
  start(req: StartReq!): Found!
  plain(page: PlainIn, q: String): Found!
}
type Mutation {
  make(input: Item!): Boolean!
  change(input: Item!): Boolean!
}
type Found { rows: [String!]! }
input PageIn { limit: Int offset: Int sort: String! }
input Req { q: String page: PageIn }
input StartReq { q: String page: StartIn }
input StartIn { limit: Int! offset: Int! sort: String! }
input PlainIn { limit: Int offset: Int }
input Item { kind: String level: Level tags: [String!] sub: Sub next: Item }
input Sub { kind: String! }
`

func limitsHook(m *Model) error {
	m.App.Name = "acme"
	page := func(field, at string) error {
		return m.Page(m.Field(field), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: at + ".limit", Offset: at + ".offset", Items: "rows"})
	}
	makes, change := m.Field("make"), m.Field("change")
	makes.Arg("input.kind").Choices, makes.Arg("input.tags").Choices = []string{"red", "blue"}, []string{"a", "b"}
	makes.Arg("input.level").Choices, makes.Arg("input.sub.kind").Choices = []string{"low", "HIGH"}, []string{"x"}
	change.Arg("input.kind").Choices = []string{"green"}
	return steps(page("find", "page"), page("deep", "req.page"), page("start", "req.page"), page("plain", "page"))
}

const limitsMain = `package main

import (
	"context"
	"fmt"
	"os"

	"example.com/fixtures/list"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

func main() {
	root := &cobra.Command{Use: "acme", SilenceUsage: true}
	app := list.MustMount(root, list.Code{}, commands.Options{Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
		fmt.Printf("%s\n", r.Variables)
		data := "{\"" + r.Operation + "\":true}"
		if r.Kind == commands.KindQuery {
			data = "{\"" + r.Operation + "\":{\"rows\":[]}}"
		}
		return &commands.Response{Data: []byte(data)}, nil
	}})
	commands.End(app.Execute(os.Args[1:]))
}
`

func TestTheNamedLimits(t *testing.T) {
	t.Parallel()
	bin := program(t, limitsSDL, limitsMain, Config{InputObjects: InputObjects{Flatten: commandspec.Ptr(2)}}, limitsHook)
	runCases(t, bin, []runCase{
		{"a page makes the object: --all", "find --all", "", "missing --sort (or sort in --page-json)"},
		{"a page makes the object: --limit", "find --limit 5", "", "missing --sort"},
		{"the object is null", "deep --page-json null --all", "", "missing --sort (or page.sort in --req-json)"},
		{"a nested object", "deep --all", "", "missing --sort (or page.sort in --req-json)"},
		{"a page with it", "deep --all --sort s", `{"req":{"page":{"sort":"s","limit":100,"offset":0}}}`, ""},
		{"one request without the object", "deep --q a", `{"req":{"q":"a"}}`, ""},
		{"nor one whose page has a start", "start --q a", `{"req":{"q":"a"}}`, ""},
		{"with a start and the field", "start --sort s", `{"req":{"page":{"sort":"s","limit":100,"offset":0}}}`, ""},
		{"with a start and --all", "start --all", "", "missing --sort"},
		{"an object that needs nothing", "plain --all", `{"page":{"limit":100,"offset":0}}`, ""},
		{"a choice in JSON, in another case", `make --input-json {"kind":"RED","tags":["B"],"sub":{"kind":"x"}}`, `{"input":{"kind":"red","tags":["b"],"sub":{"kind":"x"}}}`, ""},
		{"no choice in JSON", `make --input-json {"kind":"green"}`, "", "--input-json: input.kind is not one of red|blue"},
		{"in a list", `make --input-json {"tags":["a","c"]}`, "", "input.tags[1] is not one of a|b"},
		{"in an object in it", `make --input-json {"sub":{"kind":"y"}}`, "", "input.sub.kind is not one of x"},
		{"in the JSON of that object", `make --input-sub-json {"kind":"y"}`, "", "input.sub.kind is not one of x"},
		{"null stays null", `make --input-json {"kind":null}`, `{"input":{"kind":null}}`, ""},
		{"a value that differs in case from a choice", `make --input-json {"level":"Low"}`, "", "input.level is a value this command does not take"},
		{"the same type further down", `make --input-json {"next":{"kind":"green"}}`, `{"input":{"next":{"kind":"green"}}}`, ""},
		{"another command's choices", `change --input-json {"kind":"green","level":"Low"}`, `{"input":{"kind":"green","level":"Low"}}`, ""},
		{"which are not the first's", `change --input-json {"kind":"red"}`, "", "input.kind is not one of green"},
	})
}

// A page in an object that needs a field nobody can give is told when
// generating.
func TestAPageThatCannotBeAskedFor(t *testing.T) {
	t.Parallel()
	hook := func(change func(c *commandspec.Command) error) func(*Model) error {
		return func(m *Model) error {
			c := m.Field("find")
			return steps(m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "page.limit", Offset: "page.offset", Items: "rows"}), change(c), nil)
		}
	}
	_, err := front(t, limitsSDL, Config{}, Hook(hook(func(c *commandspec.Command) error {
		c.Whole("page").Flag, c.Arg("page.sort").Flag = "", ""
		return nil
	})))
	if err == nil || !strings.Contains(err.Error(), "command find: the setting Paging: a page needs page.sort, which nobody can give") {
		t.Errorf("no flag: %v", err)
	}
	filled := func(fill func(m *Model, c *commandspec.Command, arg, code string) error) error {
		_, err := front(t, limitsSDL, Config{}, Hook(func(m *Model) error {
			return steps(hook(func(*commandspec.Command) error { return nil })(m), fill(m, m.Field("find"), "page.sort", "Sort"))
		}))
		return err
	}
	if err := filled((*Model).FillWhenGiven); err == nil || !strings.Contains(err.Error(), `FillWhenGiven("Sort")`) || !strings.Contains(err.Error(), "use Fill") {
		t.Errorf("FillWhenGiven: %v", err)
	}
	if err := filled((*Model).Fill); err != nil {
		t.Errorf("Fill: %v", err)
	}
}
