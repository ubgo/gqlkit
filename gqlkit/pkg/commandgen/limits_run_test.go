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
  wipe(id: ID!): Boolean!
  drop(id: ID!, force: Boolean): Boolean!
  tidy: Boolean!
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
	m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe {id}?", Risky: true}
	m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id}?", Risky: true}
	m.Field("tidy").Confirm = &commandspec.Confirm{Message: "Tidy?"}
	m.Add(&commandspec.Command{Name: "purge", Summary: "Purge", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Risky: true}})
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
	on := os.Getenv("TERMINAL") != ""
	app := list.MustMount(root, list.Code{PurgeCommand: func(c *commands.Ctx, _ list.PurgeInput) error {
		if err := c.Confirm("Purge?"); err != nil {
			return err
		}
		fmt.Println("purged")
		return nil
	}}, commands.Options{Terminal: &commands.Terminal{In: on, Out: on, Err: on}, Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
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
	const both = "pass --yes and --force for yes"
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
		{"risky: nothing", "wipe --id 1", "", both},
		{"risky: -y alone", "wipe --id 1 -y", "", both},
		{"risky: --force alone", "wipe --id 1 --force", "", both},
		{"risky: both", "wipe --id 1 -y --force", `{"id":"1"}`, ""},
		{"risky: turned off again", "wipe --id 1 -y --force=false", "", both},
		{"risky: an argument called force", "drop --id 1 --force -y", "", "pass --yes and --cli-force for yes"},
		{"risky: and its flag", "drop --id 1 --force -y --cli-force", `{"id":"1","force":true}`, ""},
		{"not risky", "tidy -y", `{}`, ""},
		{"not risky has no --force", "tidy -y --force", "", "unknown flag: --force"},
		{"risky in Go", "purge -y", "", both},
	})
	for args, want := range map[string]string{
		"wipe --id 1 --dry-run": `"confirm":"Wipe 1?"`, "purge -y --force": "purged", "wipe --help": "--force", "describe --json wipe": `"risky":true`,
		"describe --llms": "pass --yes and --force without a terminal",
	} {
		if out, err := runOnce(t, bin, nil, args); err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v, want %s in\n%s", args, err, want, out)
		}
	}
	// A terminal is asked though -y was typed, but not with both.
	for args, asks := range map[string]bool{"wipe --id 1 -y": true, "wipe --id 1 -y --force": false, "tidy -y": false} {
		if out, _ := runOnce(t, bin, []string{"TERMINAL=1"}, args); strings.Contains(out, "[y/N]") != asks {
			t.Errorf("%s: asks %t is wrong:\n%s", args, !asks, out)
		}
	}
}

// The settings that take the way to answer a risky command away.
func TestRiskyNeedsItsFlags(t *testing.T) {
	t.Parallel()
	risky := func(m *Model) error {
		m.Field("deleteWidget").Confirm = &commandspec.Confirm{Risky: true}
		return nil
	}
	for name, tc := range map[string]struct {
		flags map[string]commandspec.FlagSetting
		hook  func(*Model) error
		want  string
	}{
		"off":            {map[string]commandspec.FlagSetting{commandspec.FlagForce: {Off: true}}, noHook, "Config.Flags turns off --force, which Confirm.Risky needs"},
		"NoFlags":        {nil, func(m *Model) error { m.Field("deleteWidget").NoFlags = []string{"force"}; return nil }, "NoFlags drops --force, which Confirm.Risky needs"},
		"--yes is force": {map[string]commandspec.FlagSetting{commandspec.FlagYes: {Name: "force"}}, noHook, "--force is given by both"},
		"a wrapper": {nil, func(m *Model) error {
			m.Field("widget").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Risky: true}
			return nil
		}, "Custom.Risky is for a command written in Go"},
		"renamed":                           {map[string]commandspec.FlagSetting{commandspec.FlagForce: {Name: "really", Short: "f"}}, noHook, ""},
		"--yes is force, and force another": {map[string]commandspec.FlagSetting{commandspec.FlagYes: {Name: "force"}, commandspec.FlagForce: {Name: "really"}}, noHook, ""},
	} {
		_, err := buildFront(t, func(c *Config) { c.Flags = tc.flags }, both(risky, tc.hook))
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
	// Without a risky command another name for --yes clashes with nothing.
	res, err := buildFront(t, func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Name: "force"}} }, noHook)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(res.Files["describe.json"]), `"key": "force"`) {
		t.Error("an app with no risky command describes the flag")
	}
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
