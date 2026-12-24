package commandgen

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// runSDL has what the library's sample does not: fields of nested and optional
// objects a hook sets, words for them, scalars without a kind, lists of lists.
const runSDL = `
scalar Money
scalar JSON
scalar Day
enum Level { LOW HIGH }
type Query {
  pages(page: Int!, size: Int!, q: String): Page!
  boxes(box: Box, level: Level = LOW): [Item!]!
}
type Mutation {
  make(input: Make!, level: Level = LOW): Boolean!
  move(at: [[Int!]!]!, price: Money, prices: [Money!], extra: JSON, tags: [String!], on: Day, n: Int! = 4): Boolean!
  drop(input: Drop!): Boolean!
  mark(seal: Seal, note: String): Boolean!
  load(text: String!, note: String): Boolean!
  loadBox(text: String!): Boolean!
  wipe(opts: Opts = {days: 0, deep: {force: true}}): Boolean!
  keep(key: String!, value: String): Kept!
}
type Page { rows: [Item!]! more: Boolean! }
type Item { id: ID! }
type Kept { added: [String!]! }
input Make { title: String! box: Box! note: String style: Style count: Int! source: String weight: Int }
input Drop { reason: String note: String }
input Box { team: ID size: Int! = 1 }
input Seal { by: ID text: String }
input Opts { days: Int = 30 deep: Deep = {force: true, note: "x"} }
input Deep { force: Boolean = false note: String times: Int = 1 }
input Style { tone: String border: Level = HIGH depth: Int }
`

func runHook(m *Model) error {
	m.App.Name = "acme"
	makes, move, boxes, drop := m.Field("make"), m.Field("move"), m.Field("boxes"), m.Field("drop")
	if err := steps(
		m.Page(m.Field("pages"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "size", HasNext: "more", Items: "rows"}),
		m.Positional(makes, "input.title"),
		m.Fill(makes, "input.box", "Crate"),
		m.Fill(makes, "input.count", "Count"),
		m.Set(makes, "input.source", "cli"),
		m.FillWhenGiven(boxes, "box.team", "Team"),
	); err != nil {
		return err
	}
	makes.Arg("input.count").Flag = "count"
	makes.Arg("input.weight").Default = 2
	makes.Arg("input.box.team").Flag, makes.Arg("input.box.size").Flag = "", ""
	makes.Confirm = &commandspec.Confirm{Message: "Make {title} at {level}, {input.style.border}, {input.note}?", If: "Asks"}
	move.Arg("n").Default = 9
	move.Arg("tags").Default = []string{"a", "b"}
	move.Arg("extra").Default = map[string]any{"k": 1}
	drop.Arg("input.note").Flag = ""
	// A file as a word, with its flag beside it and without one.
	load, loadBox := m.Field("load"), m.Field("loadBox")
	if err := steps(m.Positional(load, "text", "note"), m.Positional(loadBox, "text")); err != nil {
		return err
	}
	load.Arg("text").File, load.Arg("note").File = true, true
	m.Field("keep").Arg("value").Secret = true
	if err := m.Fill(m.Field("mark"), "seal.by", "Sealer"); err != nil {
		return err
	}
	m.Field("mark").Arg("seal.by").Flag = "by"
	m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe {opts.days} {opts.deep.force} {opts.deep.times} {opts.deep.note}?", If: "Wipes"}
	loadBox.Arg("text").File, loadBox.Arg("text").Flag = true, ""
	return nil
}

const runMain = `package main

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
	app := list.MustMount(root, list.Code{
		Crate: func(*commands.Ctx) (list.Box, error) { return list.Box{Team: commands.Some[commands.ID]("t1")}, nil },
		Team:  func(*commands.Ctx) (commands.ID, error) { return "t1", nil },
		Sealer: func(*commands.Ctx) (commands.ID, error) { return commands.ID(os.Getenv("SEALER")), nil },
		Count: func(*commands.Ctx) (int, error) { return 7, nil },
		Wipes: func(a list.WipeArgs) bool {
			deep, _ := a.Opts.Deep.Get()
			days, _ := a.Opts.Days.Get()
			force, _ := deep.Force.Get()
			times, _ := deep.Times.Get()
			fmt.Fprintln(os.Stderr, "wipes", days, force, times)
			return true
		},
		Asks: func(a list.MakeArgs) bool {
			style, _ := a.Input.Style.Get()
			border, _ := style.Border.Get()
			fmt.Fprintf(os.Stderr, "asked %s %s %s\n", a.Input.Title, *a.Level, border)
			return a.Input.Title == "ask"
		},
	}, commands.Options{Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
		fmt.Printf("%s\n", r.Variables)
		return &commands.Response{Data: []byte(map[string]string{"pages": ` + "`" + `{"pages":{"rows":[],"more":false}}` + "`" + `, "boxes": ` + "`" + `{"boxes":[]}` + "`" + `}[r.Command])}, nil
	}})
	commands.End(app.Execute(os.Args[1:]))
}
`

// TestGeneratedRuns builds a generated program and looks at what it sends.
func TestGeneratedRuns(t *testing.T) {
	t.Parallel()
	bin := program(t, runSDL, runMain, Config{
		InputObjects: InputObjects{Flatten: commandspec.Ptr(2)},
		Scalars:      map[string]string{"JSON": commandspec.ArgJSON, "Day": commandspec.ArgDate},
	}, runHook)
	file := filepath.Join(t.TempDir(), "values.env")
	if err := os.WriteFile(file, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runCases(t, bin, []runCase{
		{"required paging starts at the first page", "pages", `{"page":1,"size":100}`, ""},
		{"a page of the person's", "pages --page 3 --size 5 --q x", `{"page":3,"size":5,"q":"x"}`, ""},
		{"an optional object nobody fills", "mark --note n", `{"note":"n"}`, ""},
		{"but its other field", "mark --text t", `{"seal":{"text":"t"}}`, ""},
		{"and its flag", "mark --by b", `{"seal":{"by":"b"}}`, ""},
		{"the defaults of an object left out", "wipe", "", "wipes 0 true 1\n{\"code\":\"confirmation_required\",\"message\":\"Wipe 0 true 1 (none)?"},
		{"of one that is given", "wipe --days 5", "", "wipes 5 true 1\n{\"code\":\"confirmation_required\",\"message\":\"Wipe 5 true 1 x?"},
		{"of the one in it", "wipe --times 5", "", "wipes 30 false 5\n{\"code\":\"confirmation_required\",\"message\":\"Wipe 30 false 5 (none)?"},
		{"the word, the fills, Set and Default", "make a", `{"input":{"title":"a","box":{"team":"t1"},"source":"cli","weight":2,"count":7}}`, "asked a LOW \n"},
		{"the flag beside a fill", "make --title a --count 0 --weight 4", `{"input":{"title":"a","box":{"team":"t1"},"source":"cli","weight":4,"count":0}}`, ""},
		{"JSON beside a fill, null kept", `make --input-json {"title":"j","count":1,"note":null,"weight":null,"style":{"depth":5}}`, `{"input":{"title":"j","box":{"team":"t1"},"note":null,"style":{"depth":5},"count":1,"source":"cli","weight":null}}`, ""},
		{"flags two objects deep", "make a --border low --depth 3", `{"input":{"title":"a","box":{"team":"t1"},"style":{"border":"LOW","depth":3},"source":"cli","weight":2,"count":7}}`, "asked a LOW LOW"},
		{"null for an object of the person's", `make a --input-json {"style":null}`, `{"input":{"title":"a","box":{"team":"t1"},"style":null,"source":"cli","weight":2,"count":7}}`, ""},
		{"null for it and a flag of its field", `make a --input-json {"style":null} --depth 3`, "", "--input-json gives no object at input.style"},
		{"JSON for what a hook sets", `make a --input-json {"source":"loud"}`, "", "input.source"},
		{"JSON for what a hook fills", `make a --input-json {"box":{"team":"t2"}}`, "", "input.box, which the command itself fills"},
		{"null for an object a hook fills", `make a --input-json {"box":null}`, "", "input.box, which the command itself fills"},
		{"the word and the JSON", `make a --input-json {"title":"b"}`, "", "both give input.title"},
		{"no title", "make", "", "TITLE (or --title, or title in --input-json)"},
		{"the question shows defaults", "make ask", "", "Make ask at LOW, (none), (none)?"},
		{"the question shows what is given", "make ask --level high --note hi --border low --yes", `{"input":{"title":"ask","box":{"team":"t1"},"note":"hi","style":{"border":"LOW"},"source":"cli","weight":2,"count":7},"level":"HIGH"}`, "asked ask HIGH LOW"},
		{"defaults of a hook", "move --at [[1,2],[3]]", `{"at":[[1,2],[3]],"extra":{"k":1},"tags":["a","b"],"n":9}`, ""},
		{"values over the defaults", "move --at [] --price 5 --prices 1 --prices x --extra null --tags c --on 2026-01-31 --n 0", `{"at":[],"price":"5","prices":["1","x"],"extra":null,"tags":["c"],"on":"2026-01-31","n":0}`, ""},
		{"a list that is none", "move --at 5", "", "--at must be a JSON list"},
		{"an item of the wrong kind", `move --at [["a"]]`, "", "at[0][0]"},
		{"an optional object left out", "boxes", `{}`, ""},
		{"a fill with its object", "boxes --size 2", `{"box":{"team":"t1","size":2}}`, ""},
		{"an empty required object", "drop", "", "--input-json (or a flag of its fields)"},
		{"a field without a flag", `drop --input-json {"note":"n"}`, `{"input":{"note":"n"}}`, ""},
		{"a file as a word", "load " + file, `{"text":"A=1\n"}`, ""},
		{"a file by its flag", "load --text " + file, `{"text":"A=1\n"}`, ""},
		{"a file by its flag, with @", "load --text @" + file, `{"text":"A=1\n"}`, ""},
		{"a file as a word with no flag", "load-box " + file, `{"text":"A=1\n"}`, ""},
		{"stdin as a word", "load-box -", `{"text":"in"}`, ""},
		{"stdin twice", "load - -", "", "both read stdin"},
		{"an optional secret left out", "keep --key a", `{"key":"a"}`, ""},
		{"an optional secret", "keep --key a --value-stdin", `{"key":"a","value":"in"}`, ""},
		{"a table with nothing to show", "keep --key a -o table", "", "there is no format"},
		{"no such file", "load-box " + file + ".none", "", "TEXT cannot be read"},
		{"no file", "load-box", "", "TEXT"},
	})
}

// program builds a command line from a schema, hooks and a main, and gives its
// path.
func program(t *testing.T, sdl, main string, cfg Config, hook func(*Model) error, more ...Option) string {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	dir := module(t)
	if err := cmpErrs(os.WriteFile(schema, []byte(sdl), 0o600), os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o600)); err != nil {
		t.Fatal(err)
	}
	cfg.Schema, cfg.Package = []string{schema}, "list"
	res, err := Build(cfg, append(more, Hook(hook))...)
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range walk(res) {
		t.Error(fault)
	}
	if err := res.write(filepath.Join(dir, "list")); err != nil {
		t.Fatal(err)
	}
	goIn(t, dir, "build", "-o", "acme", ".")
	// What Generate does before it writes, with the library in go.mod.
	if err := res.vet(filepath.Join(dir, "list")); err != nil {
		t.Error(err)
	}
	return filepath.Join(dir, "acme")
}

// runCase is a command line, the variables it sends ("" where it is refused)
// and a part of what it says.
type runCase struct{ name, args, sent, says string }

func runCases(t *testing.T, bin string, cases []runCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out, errs strings.Builder
			args := strings.Fields(tc.args)
			for i := range args {
				args[i] = strings.Trim(args[i], "'") // '' is an empty text
			}
			cmd := exec.CommandContext(t.Context(), bin, args...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader("in"), &out, &errs
			failed := cmd.Run() != nil
			sent, _, _ := strings.Cut(out.String(), "\n")
			if !sameJSON(sent, tc.sent) {
				t.Errorf("sent %s, want %s\n%s", sent, tc.sent, errs.String())
			}
			if !strings.Contains(errs.String(), tc.says) {
				t.Errorf("says %s, want %s", errs.String(), tc.says)
			}
			if tc.sent == "" && !failed {
				t.Error("exit 0")
			}
		})
	}
}

// runOnce runs one command line and gives all it prints.
func runOnce(t *testing.T, bin string, env []string, args string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, strings.Fields(args)...)
	cmd.Env, cmd.Stdin = append(os.Environ(), env...), strings.NewReader("in\n")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// sameJSON compares two JSON texts, or two empty ones.
func sameJSON(a, b string) bool {
	x, errA := decodeJSON([]byte(a))
	y, errB := decodeJSON([]byte(b))
	return a == b || errA == nil && errB == nil && reflect.DeepEqual(x, y)
}
