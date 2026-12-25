package commands_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table/tablerun"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

// The medium and low findings of the second blind test, by number; each test
// walks the shapes of its class.

const portSDL = `
input List { offset: Int limit: Int }
type Total { total: Int! }
type Boat { id: ID! key: String }
type Boats { rows: [Boat!]! page: Total! }
type Query { boat(id: ID!, ids: [Int!]): Boat fleet(list: List): Boats! ping(port: String): String! }
type Mutation { sink(id: ID!, port: String, key: String): Boat! }`

// TestImportNames (14): a package never gets a name the generated code uses.
func TestImportNames(t *testing.T) {
	names := []string{"string", "int", "len", "nil", "true", "error", "any", "range", "type"}
	files, err := filepath.Glob("contrib/*/example/cmdlist/*_gen.go")
	if err != nil || len(files) < 10 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Obj != nil && id.Name != "_" && id.Name == strings.ToLower(id.Name) {
				names = append(names, id.Name)
			}
			return true
		})
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		_, _ = renderSDL(t, portSDL, blocks(`{{ define "file/x" }}// {{ import "strings" }} {{ import "example.com/x/`+name+`" }}{{ end }}`), afterwards(func(f cligen.Files) {
			if !strings.Contains(string(f["x_gen.go"]), " "+name+"2\n") {
				t.Errorf("%s keeps its name: %s", name, f["x_gen.go"])
			}
		}))
	}
}

func TestRound2Refused(t *testing.T) {
	op := func(f func(op *cligen.Operation)) cligen.Option {
		return edit(func(g *cligen.Graph) { f(g.Op("sink")) })
	}
	for _, c := range []struct {
		name string
		opts []cligen.Option
		want string
	}{
		{"15 after print", []cligen.Option{op(func(o *cligen.Operation) { o.Annotate(note{}) }), blocks(`{{ define "command/print+Note" }}println(){{ end }}`)}, "command/answer+Note"},
		{"15 after run", []cligen.Option{op(func(o *cligen.Operation) { o.Annotate(note{}) }), blocks(`{{ define "command/run+Note" }}println(){{ end }}`)}, "command/answer+Note"},
		{"17 required lost, one argument", []cligen.Option{blocks(`{{ define "arg/flag/sink.id" }}
			argID := flags.StringP("id", "i", "", ""){{ end }}`)}, "MarkFlagRequired"},
		{"17 required lost, by annotation", []cligen.Option{op(func(o *cligen.Operation) { o.Arg("id").Annotate(note{}) }), blocks(`{{ define "arg/flag@Note" }}
			{{ .GoName }} := flags.String({{ go .Flag }}, "", ""){{ end }}`)}, "MarkFlagRequired"},
		{"19 a file asks for more than the flag", []cligen.Option{queryFiles(t, "mutation($id: ID!, $port: String!, $key: String) { sink(id: $id, port: $port, key: $key) { id } }")}, "--port"},
		{"19 a hook too", []cligen.Option{op(func(o *cligen.Operation) { o.Arg("id").Required = false })}, "--id"},
		{"20 no field to mask", []cligen.Option{allExtensions, op(func(o *cligen.Operation) { o.Annotate(secret.Fields()) })}, "no fields"},
		{"20 an empty path", []cligen.Option{allExtensions, op(func(o *cligen.Operation) { o.Annotate(secret.Fields("")) })}, "secret:"},
		{"20 an empty question", []cligen.Option{allExtensions, op(func(o *cligen.Operation) { o.Annotate(confirm.Ask(" ")) })}, "no question"},
		{"20 an empty column", []cligen.Option{allExtensions, op(func(o *cligen.Operation) { o.Annotate(table.Columns("id", "")) })}, "table:"},
		{"21 a block that renders itself", []cligen.Option{blocks(`{{ define "command/print/sink" }}{{ render "command/print" . }}{{ end }}`)}, "renders itself"},
		{"21 for every command", []cligen.Option{blocks(`{{ define "command/print" }}{{ render "command/print" . }}{{ end }}`)}, "renders itself"},
		{"21 around two", []cligen.Option{blocks(`{{ define "command/before" }}{{ render "command/answer" . }}{{ end }}{{ define "command/answer" }}{{ render "command/before" . }}{{ end }}`)}, "renders itself"},
		{"22 two Every for one argument", []cligen.Option{cligen.Extensions(fill.Extension(fill.Every("port", "A"), fill.Every("port", "B")))}, "port"},
		{"31 bytes", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("boat").Arg("ids").GoType = "[]uint8" })}, "GoType"},
		{"31 bytes by the other name", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("boat").Arg("ids").GoType = "[]byte" })}, "GoType"},
		{"31 no type a flag has", []cligen.Option{op(func(o *cligen.Operation) { o.Arg("id").GoType = "time.Time" })}, "GoType"},
		{"31 a list of lists", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("boat").Arg("ids").GoType = "[][]int" })}, "GoType"},
		{"31 none", []cligen.Option{op(func(o *cligen.Operation) { o.Arg("id").GoType = "" })}, "GoType"},
		{"38 a helper of an extension", []cligen.Option{helper("words"), blocks(`{{ define "words" }}2{{ end }}`)}, `"words"`},
		{"38 two templates", []cligen.Option{blocks(`{{ define "command/print" }}return c.app.Print(1){{ end }}`), blocks(`{{ define "command/print" }}return c.app.Print(2){{ end }}`)}, "two of your templates"},
		{"40 no template", []cligen.Option{cligen.Templates(nil)}, "nil"},
		{"40 no extension", []cligen.Option{cligen.Extensions(nil)}, "nil"},
		{"40 no hook", []cligen.Option{cligen.Hooks(nil)}, "nil"},
		{"40 a hook that gives none", []cligen.Option{cligen.Hooks(func(cligen.Generator) cligen.Generator { return nil })}, "nil"},
		{"40 no operation", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Operations = append(g.Operations, nil) })}, "nil"},
		{"40 no argument", []cligen.Option{allExtensions, op(func(o *cligen.Operation) { o.Args = append(o.Args, nil) })}, "nil"},
		{"40 an operation of its own", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) {
			g.Operations = append(g.Operations, &cligen.Operation{Name: "x", Kind: cligen.Query})
		})}, "schema"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := renderSDL(t, portSDL, c.opts...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
		})
	}
}

type withHelper struct {
	cligen.DefaultExtension
	name string
}

func (x withHelper) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("x").Parse(`{{ define "` + x.name + `" }}1{{ end }}{{ define "file/x" }}const X = {{ template "` + x.name + `" }}{{ end }}`))}
}

func helper(name string) cligen.Option { return cligen.Extensions(withHelper{name: name}) }

// inOrder reports whether the texts stand in src one after another.
func inOrder(src string, texts ...string) bool {
	for _, text := range texts {
		_, after, found := strings.Cut(src, text)
		if !found {
			return false
		}
		src = after
	}
	return true
}

func TestRound2Generated(t *testing.T) {
	everything := edit(func(g *cligen.Graph) {
		g.Op("sink").Arg("key").Annotate(secret.Stdin())
		g.Op("sink").Annotate(confirm.Ask("Sink {id}?"), table.Columns("id"), note{})
		g.Op("fleet").Annotate(confirm.Ask("Read?"), table.Rows("rows", "id"), paging.All(5))
	})
	own := blocks(`{{ define "command/before+Note" }}println("before"){{ end }}{{ define "command/ask+Note" }}println("after the yes"){{ end }}`)
	for _, c := range []struct {
		name string
		opts []cligen.Option
		file string
		want []string
	}{
		{"16 the project's after the question", []cligen.Option{allExtensions, everything, own}, "mutation_sink_gen.go", []string{`println("before")`, "confirmrun.Ask", `println("after the yes")`, "c.app.Send"}},
		{"35 wrong use before anything is asked", []cligen.Option{allExtensions, everything, own}, "mutation_sink_gen.go", []string{"ReadJSONFlag", "secretrun.Read", "confirmrun.Ask"}},
		{"35 paging too", []cligen.Option{allExtensions, everything, own}, "query_fleet_gen.go", []string{"ReadJSONFlag", "pagingrun.Check", "confirmrun.Ask", "pagingrun.Send"}},
		{"22 With wins over Every", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("ping").Arg("port").Annotate(fill.With("Mine")) }), cligen.Extensions(fill.Extension(fill.Every("port", "Port")))}, "query_ping_gen.go", []string{"c.fill.Mine(cmd)"}},
		{"22 and Every fills the rest", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("ping").Arg("port").Annotate(fill.With("Mine")) }), cligen.Extensions(fill.Extension(fill.Every("port", "Port")))}, "mutation_sink_gen.go", []string{"c.fill.Port(cmd)"}},
		{"17 marked by the block", []cligen.Option{blocks(`{{ define "arg/flag/sink.id" }}
			argID := flags.StringP("id", "i", "", "")
			_ = cmd.MarkFlagRequired("id"){{ end }}`)}, "mutation_sink_gen.go", []string{`flags.StringP("id", "i"`}},
		{"40 no import, no brackets", []cligen.Option{blocks(`{{ define "file/x" }}const X = 1{{ end }}`)}, "x_gen.go", []string{"package cmdlist\n\nconst X"}},
		{"39 a column's title", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) {
			g.Op("boat").Select("__typename id").Annotate(table.Columns("__typename", "id"))
		})}, "query_boat_gen.go", []string{`"TYPENAME=__typename"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := renderSDL(t, portSDL, c.opts...)
			if err != nil {
				t.Fatal(err)
			}
			if !inOrder(string(files[c.file]), c.want...) {
				t.Errorf("%s", files[c.file])
			}
		})
	}
}

// folder is a new folder inside this module, with the schema in it.
func folder(t *testing.T, files map[string]string) cligen.Config {
	t.Helper()
	dir, err := os.MkdirTemp(".", "owntest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	files["s.graphql"] = portSDL
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cligen.Config{Schema: []string{filepath.Join(dir, "s.graphql")}, Output: dir, Package: "port"}
}

// TestBuildConstraints (26): of the files written by hand only those go
// build would take are read.
func TestBuildConstraints(t *testing.T) {
	cfg := folder(t, map[string]string{
		"os_linux.go": "package port\n\nconst OS = 1\n", "os_windows.go": "package port\n\nconst OS = 2\n",
		"pro.go": "//go:build pro\n\npackage port\n\nconst Pro = true\n", "free.go": "//go:build !pro\n\npackage port\n\nconst Pro = false\n",
		"tool.go": "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
	})
	if err := cligen.Generate(cfg); err != nil {
		t.Error(err)
	}
}

// TestAllOrNothing (30): when one file cannot be written, none is.
func TestAllOrNothing(t *testing.T) {
	cfg := folder(t, map[string]string{})
	if err := cligen.Generate(cfg); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(cfg.Output, "query_ping_gen.go")
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		all := ""
		list, _ := os.ReadDir(cfg.Output)
		for _, f := range list {
			b, _ := os.ReadFile(filepath.Join(cfg.Output, f.Name()))
			all += f.Name() + "\n" + string(b)
		}
		return all
	}
	before := read()
	change := edit(func(g *cligen.Graph) {
		for _, op := range g.Operations {
			op.Short = "changed"
		}
	})
	if err := cligen.Generate(cfg, change); err == nil || read() != before {
		t.Errorf("%v: the folder changed", err)
	}
	// A file nobody may write is replaced like the others.
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(cfg.Output, "query_fleet_gen.go"), 0o400); err != nil {
		t.Fatal(err)
	}
	err := cligen.Generate(cfg, change)
	if stale, _ := cligen.Stale(cfg, change); err != nil || len(stale) > 0 || strings.Contains(read(), ".cligen") {
		t.Errorf("%v: half written, %v is old", err, stale)
	}
}

func words(use ...string) *cobra.Command {
	root := &cobra.Command{Use: "x"}
	for _, u := range use {
		root.AddCommand(&cobra.Command{Use: u, RunE: func(*cobra.Command, []string) error { return nil }})
	}
	return root
}

// TestRunOnce (12): a root holds the flags of its run, -y too.
func TestRunOnce(t *testing.T) {
	root := words("a")
	if code := (&commands.App{}).Run(root, []string{"a"}); code != 0 {
		t.Fatal(code)
	}
	for _, app := range []*commands.App{{}, {}} {
		if !panics(func() { app.Run(root, []string{"a"}) }) {
			t.Error("a second run")
		}
	}
}

// TestTwoOfOneName (13): however the two came in.
func TestTwoOfOneName(t *testing.T) {
	leaf := func(use string, aliases ...string) *cobra.Command {
		return &cobra.Command{Use: use, Aliases: aliases, RunE: func(*cobra.Command, []string) error { return nil }}
	}
	for name, build := range map[string]func(root *cobra.Command){
		"by hand":        func(r *cobra.Command) { r.AddCommand(leaf("a"), leaf("a")) },
		"added first":    func(r *cobra.Command) { r.AddCommand(leaf("a")); commands.Add(r, "a", leaf("a")) },
		"added last":     func(r *cobra.Command) { commands.Add(r, "a", leaf("a")); r.AddCommand(leaf("a")) },
		"in a group":     func(r *cobra.Command) { commands.Add(r, "g a", leaf("a")); commands.Add(r, "g a", leaf("a")) },
		"an alias":       func(r *cobra.Command) { r.AddCommand(leaf("a"), leaf("b", "a")) },
		"over cobra, ok": func(r *cobra.Command) { r.AddCommand(leaf("a"), leaf("b", "completion")) },
		"by hand, ok":    func(r *cobra.Command) { r.AddCommand(leaf("a"), leaf("b", "c")) },
		"two groups, ok": func(r *cobra.Command) { commands.Add(r, "g a", leaf("a")); commands.Add(r, "h a", leaf("a")) },
	} {
		root := &cobra.Command{Use: "x"}
		build(root)
		if got := panics(func() { (&commands.App{Stdout: &strings.Builder{}}).Run(root, []string{"help"}) }); got == strings.HasSuffix(name, "ok") {
			t.Errorf("%s: refused %v", name, got)
		}
	}
}

// TestJSONFlagTwice (23): two packages with the table extension share one
// --json; the program's own is a mistake that is named.
func TestJSONFlagTwice(t *testing.T) {
	root := &cobra.Command{Use: "x"}
	if panics(func() { tablerun.JSONFlag(root); tablerun.JSONFlag(root) }) {
		t.Error("two packages")
	}
	own := &cobra.Command{Use: "x"}
	own.PersistentFlags().Bool("json", false, "mine")
	func() {
		defer func() {
			if r := fmt.Sprint(recover()); !strings.Contains(r, "table extension") {
				t.Error(r)
			}
		}()
		tablerun.JSONFlag(own)
	}()
}

// TestWrongWordBelowGroup (27): exit 2 below every group, whoever made it.
func TestWrongWordBelowGroup(t *testing.T) {
	for _, line := range []string{"nope", "api nope", "api deep nope", "gen nope", "completion nope", "help nope", "help api nope"} {
		root := words("a")
		api, deep := &cobra.Command{Use: "api"}, words("b")
		deep.Use = "deep"
		api.AddCommand(deep)
		root.AddCommand(api)
		commands.Add(root, "gen c", &cobra.Command{Use: "c", RunE: func(*cobra.Command, []string) error { return nil }})
		var out, errOut strings.Builder
		if code := (&commands.App{Stdout: &out, Stderr: &errOut}).Run(root, strings.Fields(line)); code != 2 || strings.Contains(errOut.String(), "nope") {
			t.Errorf("%s: exit %d %s", line, code, errOut.String())
		}
	}
	root := &cobra.Command{Use: "x"}
	api := words("b")
	api.Use = "api"
	root.AddCommand(api)
	var out strings.Builder
	if code := (&commands.App{Stdout: &out}).Run(root, []string{"api"}); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Errorf("the group alone: exit %d %s", code, out.String())
	}
}

// TestNumbers (32, 33): the error says how to write it, and nothing is
// rounded away.
func TestNumbers(t *testing.T) {
	try := func(add func(cmd *cobra.Command) func() any, value string) (int, string, any) {
		root := &cobra.Command{Use: "x"}
		var got any
		cmd := &cobra.Command{Use: "a"}
		read := add(cmd)
		cmd.RunE = func(*cobra.Command, []string) error { got = read(); return nil }
		root.AddCommand(cmd)
		var errOut strings.Builder
		code := (&commands.App{Stderr: &errOut}).Run(root, []string{"a", "--n=" + value})
		return code, errOut.String(), got
	}
	float := func(cmd *cobra.Command) func() any {
		v := commands.Value[float64](cmd.Flags(), "n", "")
		return func() any { return *v }
	}
	whole := func(cmd *cobra.Command) func() any {
		v := commands.Value[int32](cmd.Flags(), "n", "")
		return func() any { return *v }
	}
	flags := func(cmd *cobra.Command) func() any {
		v := commands.Values[bool](cmd.Flags(), "n", "")
		return func() any { return fmt.Sprint(*v) }
	}
	for _, c := range []struct {
		add   func(cmd *cobra.Command) func() any
		value string
		want  any    // the value, or
		says  string // a part of the error
	}{
		{float, "0", 0.0, ""}, {float, "0e-400", 0.0, ""}, {float, "-0.5", -0.5, ""}, {float, "1e-300", 1e-300, ""},
		{float, "1e-400", nil, "too small"}, {float, "-0.001e-400", nil, "too small"}, {float, "1e400", nil, "too large"},
		{float, ".5", nil, "0.5"}, {float, "5.", nil, "0.5"}, {float, "+5", nil, "0.5"}, {float, "x", nil, "0.5"},
		{whole, "-3", int32(-3), ""}, {whole, "1.5", nil, "whole"}, {whole, "3000000000", nil, "whole"}, {whole, "010", nil, "whole"},
		{flags, "true,false", "[true false]", ""}, {flags, "T", nil, "true or false"}, {flags, "1", nil, "true or false"},
	} {
		code, says, got := try(c.add, c.value)
		if c.want != nil && (code != 0 || got != c.want) || c.want == nil && (code != 2 || !strings.Contains(says, c.says)) {
			t.Errorf("%s: exit %d, %v, %s", c.value, code, got, says)
		}
	}
}

// TestAnswers (34, 36, 41): what is wrong with an answer is said as it is,
// and the address never shows what it carries.
func TestAnswers(t *testing.T) {
	ask := func(url string) commands.Error {
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(url), nil }}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ ping }", Answer: "ping"})
		var e *commands.Error
		if b, _ := json.Marshal(err); err == nil || json.Unmarshal(b, &e) != nil {
			t.Fatalf("%v", err)
		}
		return *e
	}
	for _, c := range []struct{ body, says, not string }{
		{`{"errors":"boom"}`, "no GraphQL", "not JSON"},
		{`{"errors":[{"message":"m","extensions":"x"}]}`, "no GraphQL", "not JSON"},
		{`[1]`, "no GraphQL", "not JSON"},
		{`{}`, "neither data nor errors", "end of JSON"},
		{`{"data":null}`, "neither data nor errors", "end of JSON"},
		{`<html>`, "not JSON", ""},
		{`{"data":{"ping"`, "not JSON", ""},
		{`{"data":{}}`, "ping", ""},
		{`{"data":[1]}`, "another shape", ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(c.body)) }))
		if e := ask(srv.URL); e.Code != commands.CodeError || !strings.Contains(e.Message, c.says) || c.not != "" && strings.Contains(e.Message, c.not) {
			t.Errorf("%s: %+v", c.body, e)
		}
		srv.Close()
	}
	full := url.URL{Scheme: "http", User: url.UserPassword("user", "SECRET"), Host: "127.0.0.1:1", Path: "/SECRET", RawQuery: "token=SECRET", Fragment: "SECRET"}
	broken := full
	broken.Host = "h\x7f"
	for _, url := range []string{full.String(), "http://127.0.0.1:1/?a=SECRET", "ftp://SECRET@h/SECRET", broken.String(), "://SECRET"} {
		if e := ask(url); e.Code != commands.CodeUnavailable || strings.Contains(e.Message, "SECRET") {
			t.Errorf("%s: %+v", url, e)
		}
	}
	for _, status := range []int{301, 302, 303, 307, 308} {
		got := ""
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/new" {
				http.Redirect(w, r, "/new", status)
				return
			}
			got = r.Method
			_, _ = w.Write([]byte(`{"data":{"pong":1}}`))
		}))
		e := ask(srv.URL)
		if lost := status < 307; lost != strings.Contains(e.Message, "redirect") || !lost && got != "POST" {
			t.Errorf("%d: %s %+v", status, got, e)
		}
		srv.Close()
	}
}

// TestEnumCase (39): a value that fits two in other cases is refused.
func TestEnumCase(t *testing.T) {
	for given, want := range map[string]string{"ab": "ab", "AB": "AB", "aB": "", "c": "C", "d": ""} {
		if got, err := commands.Enum("kind", given, "ab", "AB", "C"); got != want || (err != nil) != (want == "") {
			t.Errorf("%s: %q %v", given, got, err)
		}
	}
}

// TestHelpDefault (40): the help shows the default the program set, and no
// empty one.
func TestHelpDefault(t *testing.T) {
	root := words("a")
	a, _, _ := root.Find([]string{"a"})
	tablerun.FlagP(a.Flags(), "output", "o")
	commands.Values[string](a.Flags(), "ids", "")
	a.Flags().StringSlice("own", nil, "")
	_ = a.Flags().Lookup("output").Value.Set("table")
	var out strings.Builder
	(&commands.App{Stdout: &out}).Run(root, []string{"a", "--help"})
	if !strings.Contains(out.String(), `(default "table")`) && !strings.Contains(out.String(), "(default table)") || strings.Contains(out.String(), "[]") {
		t.Error(out.String())
	}
}

// TestTextAtAnyDepth: other bytes than UTF-8 are refused wherever they stand,
// and what is text passes.
func TestTextAtAnyDepth(t *testing.T) {
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return nil, commands.Exit(9, "asked", "asked") }}
	const bad = "\xe4"
	for i, v := range []any{bad, []string{"a", bad}, map[string]any{"a": []any{1, bad}}, map[string]any{bad: 1}, json.RawMessage(`{"a":"` + bad + `"}`), map[string]any{"a": json.RawMessage(`"` + bad + `"`)}} {
		if err := app.Query(&cobra.Command{}, "", map[string]any{"v": v}, nil); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Errorf("%d: %v", i, err)
		}
	}
	for i, v := range []any{"\ufffd\u00e4%s", 1, 1.5, true, nil, []int{1}, json.RawMessage(`"\\ufffd"`), map[string]any{"a": nil}} {
		if err := app.Query(&cobra.Command{}, "", map[string]any{"v": v}, nil); err == nil || err.Error() != "asked" {
			t.Errorf("text %d: %v", i, err)
		}
	}
}
