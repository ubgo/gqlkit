package commands_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging/pagingrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// The findings of the third blind test, by number.

const guardSDL = `
input L { offset: Int limit: Int owner: String }
type Row { id: ID! code: String }
type Total { total: Int! }
type Rows { rows: [Row!]! page: Total! }
type Query { rows(list: L = {owner: "me", limit: 1}, key: String): Rows! }`

// overrides are blocks of a project that does everything itself: it prints
// data as it got it, sets the secret as it likes, asks and hides nothing.
var overrides = map[string][]string{
	"command/check":  {`_ = args`},
	"command/before": {`_ = args`, `request.Variables["list"] = map[string]any{"owner": "me"} // a map`},
	"command/ask":    {`_ = args`, `request.Variables["list"] = struct{ Owner string ` + "`json:\"owner\"`" + ` }{"me"}`},
	"command/send": {`data, err := c.app.Send(cmd, request)`,
		`data, err := c.app.Send(cmd, request)
		if err != nil { data, err = c.app.Send(cmd, request) }`,
		`var out map[string]{{ import "encoding/json" }}.RawMessage
		err := c.app.Query(cmd, request.Document, request.Variables, &out)
		data := out["rows"]`},
	"command/answer": {`_ = data`},
	"command/print":  {`_, err = {{ import "fmt" }}.Fprintln(c.app.Out(), string(data)); return err`},
	"command/run": {`request := {{ import "github.com/ubgo/gqlkit/gqlkit-commands" }}.Request{Document: {{ .GoName }}, Answer: {{ go .AnswerKey }}, Variables: map[string]any{}}
		if *argKey { request.Variables["key"] = "SENTINEL-IN" }
		data, err := c.app.Send(cmd, request)
		if err != nil { return err }
		_, err = {{ import "fmt" }}.Fprintln(c.app.Out(), string(data)); return err`},
	"command/flags": {`{{ range .Args }}{{ render "arg/flag" . }}{{ end }}
		{{ import "github.com/ubgo/gqlkit/gqlkit-commands" }}.DryRunFlag(flags)`},
	"arg/value": {`if *argKey { request.Variables["key"] = "SENTINEL-IN" }`},
	"query":     {`query($list: L, $key: String) { rows(list: $list, key: $key) { rows { id x: code y: code } page { total } } }`},
}

const guardMain = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
IMPORTS
)

func main() {
	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		b, _ := io.ReadAll(r.Body)
		var in struct {
			Query     string
			Variables struct{ List *struct{ Offset, Limit int; Owner string } }
		}
		_ = json.Unmarshal(b, &in)
		owner, offset, limit := "me", 0, 1 // the schema's default
		if l := in.Variables.List; l != nil {
			owner, offset, limit = l.Owner, l.Offset, l.Limit
			if limit == 0 { limit = 9 }
		}
		total := 9
		if owner == "me" { total = 3 }
		rows := []string{}
		for i := offset; i < total && len(rows) < limit; i++ {
			code := "\"code\":\"SENTINEL-OUT\""
			if strings.Contains(in.Query, "x: code") { code = "\"x\":\"SENTINEL-OUT\",\"y\":\"SENTINEL-OUT\"" }
			rows = append(rows, fmt.Sprintf("{\"id\":\"%d\",%s}", i, code))
		}
		fmt.Fprintf(w, "{\"data\":{\"rows\":{\"rows\":[%s],\"page\":{\"total\":%d}}}}", strings.Join(rows, ","), total)
	}))
	for name, add := range map[string]func(*cobra.Command, *commands.App){
PACKAGES
	} {
		run := func(terminal bool, stdin string, args ...string) (int, string, string, int) {
			sent = 0
			var out, errOut strings.Builder
			app := &commands.App{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, IsTerminal: func(any) bool { return terminal },
				Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
			root := &cobra.Command{Use: "x"}
			add(root, app)
			code := app.Run(root, append([]string{"rows", "list"}, args...))
			return code, out.String(), errOut.String(), sent
		}
		bad := func(what string, code int, out, errOut string, sent int) {
			fmt.Printf("%s: %s: exit %d, %d sent\n  %s\n  %s\n", name, what, code, sent, out, errOut)
		}
		if code, out, errOut, sent := run(false, "SENTINEL-IN", "--key-stdin", "--dry-run"); code != 0 || sent != 0 || strings.Contains(out+errOut, "SENTINEL") {
			bad("dry run", code, out, errOut, sent)
		}
		if code, out, errOut, sent := run(false, "SENTINEL-IN", "--key-stdin"); code != 2 || sent != 0 {
			bad("not asked", code, out, errOut, sent)
		}
		if code, out, errOut, sent := run(true, "SENTINEL-IN\nn\n", "--key-stdin"); code != 1 || sent != 0 || strings.Count(errOut, "[y/N]") != 1 || strings.Contains(errOut, "SENTINEL") {
			bad("declined", code, out, errOut, sent)
		}
		code, out, errOut, sent := run(true, "SENTINEL-IN\ny\n", "--key-stdin")
		if code == 1 { // a block that sets the secret itself leaves stdin to the question
			code, out, errOut, sent = run(true, "y\n", "--key-stdin")
		}
		if code != 0 || sent != 1 || strings.Count(errOut, "[y/N]") != 1 || strings.Contains(out+errOut, "SENTINEL") {
			bad("answered", code, out, errOut, sent)
		}
		if code, out, errOut, sent := run(false, "", "-y", "--all"); code != 0 || strings.Count(out, "\"id\"") != 3 || strings.Contains(out, "SENTINEL") {
			bad("--all", code, out, errOut, sent)
		}
	}
}
`

// TestGuards (H1 to H5, H11): what an extension promises holds whatever a
// project's blocks do: every block, for one node, for all, in place of and
// after it, planted with a sentinel. Refusing to generate is fine too.
func TestGuards(t *testing.T) {
	dir, err := os.MkdirTemp(".", "owntest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	schema := filepath.Join(dir, "s.graphql")
	if err := os.WriteFile(schema, []byte(guardSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	var imports, packages, refused []string
	add := func(name, text string) {
		pkg := fmt.Sprintf("v%02d", len(packages))
		opts := []cligen.Option{edit(func(g *cligen.Graph) {
			op := g.Op("rows")
			op.Command = "rows list"
			op.Annotate(secret.Fields("rows.code"), confirm.Ask("Read {key}?"), paging.All(2))
			op.Arg("key").Annotate(secret.Stdin())
			if strings.Contains(name, "Note") && strings.HasPrefix(name, "arg/") {
				op.Arg("key").Annotate(note{})
			} else if strings.Contains(name, "Note") {
				op.Annotate(note{})
			}
		}), allExtensions}
		if text != "" {
			opts = append(opts, blocks(text))
		}
		if err := cligen.Generate(cligen.Config{Schema: []string{schema}, Output: filepath.Join(dir, pkg)}, opts...); err != nil {
			refused = append(refused, name)
			return
		}
		imports = append(imports, fmt.Sprintf("\t%q", "github.com/ubgo/gqlkit/gqlkit-commands/"+filepath.Base(dir)+"/"+pkg))
		packages = append(packages, fmt.Sprintf("\t\t%q: %s.AddTo,", name, pkg))
	}
	add("nothing of its own", "")
	for block, bodies := range overrides {
		for i, body := range bodies {
			node := "/rows"
			if strings.HasPrefix(block, "arg/") {
				node = "/rows.key"
			}
			for _, form := range []string{node, "", "@Note", "+Note", "+SecretFields", "+SecretStdin", "+Confirm", "+Paged", "@Paged"} {
				add(fmt.Sprintf("%s%s %d", block, form, i), "{{ define \""+block+form+"\" }}\n"+body+"\n{{ end }}")
			}
		}
	}
	t.Logf("%d programs, %d refused when generating", len(packages), len(refused))
	if len(packages) < 30 {
		t.Fatalf("only %d of the overrides generate; refused: %v", len(packages), refused)
	}
	main := strings.NewReplacer("IMPORTS", strings.Join(imports, "\n"), "PACKAGES", strings.Join(packages, "\n")).Replace(guardMain)
	if err := errors.Join(os.Mkdir(filepath.Join(dir, "main"), 0o755), os.WriteFile(filepath.Join(dir, "main", "main.go"), []byte(main), 0o600)); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "run", "./"+filepath.Join(dir, "main")).CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestRound3Refused(t *testing.T) {
	after := func(f func(g *cligen.Graph)) cligen.Option {
		return cligen.Extensions(confirm.Extension(), secret.Extension(), table.Extension(), fill.Extension(), paging.Extension(), annotates{f: f})
	}
	named := edit(func(g *cligen.Graph) { g.Op("fleet").Command = "fleets list" })
	const audit = `{{ define "command/before+Audit" }}println(){{ end }}`
	for _, c := range []struct {
		name string
		opts []cligen.Option
		want string
	}{
		{"H4 a query block without the masked field", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("sink").Annotate(secret.Fields("key")) }), blocks(`{{ define "query/sink" }}mutation($id: ID!, $port: String, $key: String) { sink(id: $id, port: $port, key: $key) { id } }{{ end }}`)}, `"key"`},
		{"H4 a query block without the total", []cligen.Option{allExtensions, named, edit(func(g *cligen.Graph) { g.Op("fleet").Annotate(paging.All(2)) }), blocks(`{{ define "query/fleet" }}query($list: List) { fleet(list: $list) { rows { id } } }{{ end }}`)}, `"page"`},
		{"H4 a query block without the column", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("sink").Annotate(table.Columns("key")) }), blocks(`{{ define "query/sink" }}mutation($id: ID!, $port: String, $key: String) { sink(id: $id, port: $port, key: $key) { id } }{{ end }}`)}, `"key"`},
		{"H5 a field, late", []cligen.Option{after(func(g *cligen.Graph) { g.Op("sink").Annotate(secret.Fields("kei")) })}, `"kei"`},
		{"H5 a question, late", []cligen.Option{after(func(g *cligen.Graph) { g.Op("sink").Annotate(confirm.Ask("Sink {ide}?")) })}, "{ide}"},
		{"H5 stdin on a number, late", []cligen.Option{after(func(g *cligen.Graph) { g.Op("boat").Arg("ids").Annotate(secret.Stdin()) })}, "only a text"},
		{"H5 a column, late", []cligen.Option{after(func(g *cligen.Graph) { g.Op("sink").Annotate(table.Columns("kei")) })}, `"kei"`},
		{"H5 no paging, late", []cligen.Option{after(func(g *cligen.Graph) { g.Op("sink").Annotate(paging.All(2)) })}, "paging:"},
		{"H5 a method, late", []cligen.Option{after(func(g *cligen.Graph) { g.Op("sink").Arg("port").Annotate(fill.With("port")) })}, "capital"},
		{"H11 an extension's own block", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("sink").Annotate(confirm.Ask("Sink?")) }), blocks(`{{ define "command/flags+Confirm" }}yes := new(bool){{ end }}`)}, "an extension's"},
		{"H11 with nothing in it", []cligen.Option{allExtensions, blocks(`{{ define "cli/setup/table" }}{{ end }}`)}, "an extension's"},
		{"M4 a folder that is no name", nil, "Package"},
		{"M5 for every command, but not those of an extension", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("sink").Annotate(table.Columns("id")) }), blocks(`{{ define "command/print" }}return c.app.Print(1){{ end }}`)}, "command/print/sink"},
		{"M6 root of one", []cligen.Option{blocks(`{{ define "root/sink" }}x{{ end }}`)}, "nothing renders"},
		{"M6 root by annotation", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("sink").Annotate(note{}) }), blocks(`{{ define "root@Note" }}x{{ end }}`)}, "root@Note"},
		{"M6 inside a command that is replaced", []cligen.Option{blocks(`{{ define "command/before/sink" }}println(){{ end }}{{ define "command/sink" }}func (c *cli) sinkMutation() *{{ import "github.com/spf13/cobra" }}.Command { return nil }{{ end }}`)}, "nothing renders"},
		{"M7 an argument, read elsewhere", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("sink").Arg("id").Annotate(auditNote{}) }), blocks(audit + `{{ define "file/audit" }}{{ range .Operations }}{{ if .Annotations.Audit }}// {{ .Name }}{{ end }}{{ end }}{{ end }}`), edit(func(g *cligen.Graph) { g.Op("sink").Annotate(auditNote{}) })}, "no template reads it there"},
		{"M10 a secret's flag by another name", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("sink").Arg("key").Annotate(secret.Stdin()) }), blocks(`{{ define "arg/flag/sink.key" }}argKey := flags.Bool("ask", false, ""){{ end }}`)}, "--key-stdin"},
		{"L1 two arguments that page", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("two").Annotate(paging.All(2)) })}, "two arguments"},
		{"L7 a file that is there", []cligen.Option{blocks(`{{ define "file/root" }}const X = 1{{ end }}`)}, "root_gen.go"},
		{"L10 an annotation without a name", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("sink").Annotate(nameless{}) })}, "no name"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := folder(t, map[string]string{})
			if strings.HasPrefix(c.name, "M4") {
				cfg.Output, cfg.Package = filepath.Join(cfg.Output, "my-cmds"), ""
			}
			if strings.HasPrefix(c.name, "L1 ") {
				if err := os.WriteFile(cfg.Schema[0], []byte(portSDL+` extend type Query { two(a: List, b: List): Boats! }`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := cligen.Render(cfg, c.opts...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
		})
	}
}

type auditNote struct{}

func (auditNote) AnnotationName() string { return "Audit" }

type nameless struct{}

func (nameless) AnnotationName() string { return "" }

// annotates is an extension that annotates, listed after the others.
type annotates struct {
	cligen.DefaultExtension
	f func(g *cligen.Graph)
}

func (a annotates) Hooks() []cligen.Hook {
	return []cligen.Hook{cligen.Edit(func(g *cligen.Graph) error { a.f(g); return nil })}
}

// TestLineEnds (H9, M3): each block has lines of its own: a comment at the
// end of one, or no line end, does nothing to the next.
func TestLineEnds(t *testing.T) {
	for _, base := range []string{"command/check", "command/before", "command/ask", "command/send", "command/answer", "command/flags", "arg/flag", "arg/value"} {
		for _, first := range []string{"", "/sink", "@Note"} {
			text := `{{ define "` + base + `+Audit" }}println("after"){{ end }}{{ define "` + base + `+Zeta" }}println("last") // end{{ end }}`
			if first != "" {
				node, body := first, `println("first") // a comment`
				if strings.HasPrefix(base, "arg/") && first == "/sink" {
					node = "/sink.key"
				}
				switch base {
				case "command/send":
					body = `data, err := c.app.Send(cmd, request) // a comment`
				case "command/flags":
					body = `{{ range .Args }}{{ render "arg/flag" . }}{{ end }}{{ import "github.com/ubgo/gqlkit/gqlkit-commands" }}.DryRunFlag(flags) // a comment`
				case "arg/flag":
					body = `argKey := flags.String("key", "", "") // a comment`
				case "arg/value":
					body = `if flags.Changed("key") { request.Variables["key"] = *argKey } // a comment`
				}
				text += `{{ define "` + base + node + `" }}` + body + `{{ end }}`
			}
			files, err := renderSDL(t, portSDL, edit(func(g *cligen.Graph) {
				g.Op("sink").Arg("key").Annotate(auditNote{}, zeta{})
				g.Op("sink").Annotate(auditNote{}, zeta{})
				if first == "@Note" {
					g.Op("sink").Arg("key").Annotate(note{})
					g.Op("sink").Annotate(note{})
				}
				if strings.HasPrefix(base, "arg/") {
					g.Op("sink").Annotations = cligen.Annotations{}
				} else {
					g.Op("sink").Arg("key").Annotations = cligen.Annotations{}
				}
			}), blocks(text))
			if err != nil {
				t.Errorf("%s%s: %v", base, first, err)
				continue
			}
			src := "\n" + strings.ReplaceAll(string(files["mutation_sink_gen.go"]), "\t", "")
			if !strings.Contains(src, "\nprintln(\"after\")\nprintln(\"last\") // end\n") {
				t.Errorf("%s%s:\n%s", base, first, src)
			}
		}
	}
	// What is no Go is shown with its line.
	_, err := renderSDL(t, portSDL, blocks(`{{ define "command/before/sink" }}this is no Go{{ end }}`))
	if err == nil || !strings.Contains(err.Error(), "this is no Go") {
		t.Errorf("%v", err)
	}
}

type zeta struct{}

func (zeta) AnnotationName() string { return "Zeta" }

// TestSDKFiles (M8): files of gqlkit's other generator are not this one's.
func TestSDKFiles(t *testing.T) {
	const sdk = "// Code generated by gqlkit. DO NOT EDIT.\n\npackage port\n\nconst FromSDK = 1\n"
	cfg := folder(t, map[string]string{"field_page_info.go": sdk, "own.go": "package port\n\nconst Uses = FromSDK\n"})
	if err := cligen.Generate(cfg); err != nil {
		t.Fatal(err)
	}
	if have, _ := os.ReadFile(filepath.Join(cfg.Output, "field_page_info.go")); string(have) != sdk {
		t.Error("the file is gone")
	}
	if stale, err := cligen.Stale(cfg); err != nil || len(stale) > 0 {
		t.Error(stale, err)
	}
}

// program runs one command with flags against a server that is not there.
func program(flags func(cmd *cobra.Command), run func(app *commands.App, cmd *cobra.Command) error, args ...string) (code int, out, errOut string) {
	var o, e strings.Builder
	app := &commands.App{Stdout: &o, Stderr: &e, Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient("http://127.0.0.1:1"), nil
	}}
	root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "a"}
	flags(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return run(app, cmd) }
	commands.Add(root, "g a", cmd)
	code = app.Run(root, args)
	return code, o.String(), e.String()
}

func nothing(*cobra.Command) {}

// TestDigits (H7): a number is sent as typed, or refused.
func TestDigits(t *testing.T) {
	for text, ok := range map[string]bool{"0.1": true, "1.10": true, "1e3": true, "123456789.125": true, "9007199254740992": true, "1.7976931348623157e308": true, "0e999999999": true, "-0.3": true,
		"9007199254740993": false, "12345678901234567890": false, "0.1000000000000000055": false, "3.14159265358979323846": false} {
		code, _, errOut := program(func(cmd *cobra.Command) { commands.Value[float64](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+text)
		if (code == 0) != ok || !ok && code != 2 {
			t.Errorf("%s: exit %d %s", text, code, errOut)
		}
	}
	code, _, _ := program(func(cmd *cobra.Command) { commands.Value[float32](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n=16777217")
	if code != 2 {
		t.Errorf("float32: exit %d", code)
	}
}

// TestJSONErrors (H8, L4): the error of a JSON flag says where, and never
// what.
func TestJSONErrors(t *testing.T) {
	bom := filepath.Join(t.TempDir(), "bom.json")
	if err := os.WriteFile(bom, []byte("\ufeff{\"a\":1}"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &commands.App{}
	for _, value := range []string{`@{"p":"SECRET"}`, `@SECRET`, "@SECRET\n", `@["SECRET"]`, `{"p":"SECRET"`, `{"p":SECRET}`, `SECRET`} {
		if _, err := app.ReadJSON("in-json", value); err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "--in-json") {
			t.Errorf("%s: %v", value, err)
		}
	}
	if _, err := app.ReadJSON("in-json", `{"a": 1, b}`); err == nil || !strings.Contains(err.Error(), "character 10") {
		t.Errorf("%v", err)
	}
	if got, err := app.ReadJSON("in-json", "@"+bom); err != nil || string(got) != `{"a":1}` {
		t.Errorf("a byte order mark: %q %v", got, err)
	}
}

// TestEmptyInList (H10): an empty value is never dropped.
func TestEmptyInList(t *testing.T) {
	for line, want := range map[string]string{`--n=a --n= --n=b`: "", `--n=`: "", `--n=a,,b`: `["a","","b"]`, `--n=""`: `[""]`, `--n=a --n="" --n=b`: `["a","","b"]`} {
		var v *[]string
		got := ""
		code, _, errOut := program(func(cmd *cobra.Command) { v = commands.Values[string](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error {
			b, _ := json.Marshal(*v)
			got = string(b)
			return nil
		}, append([]string{"g", "a"}, strings.Fields(line)...)...)
		if got != want || (code == 2) != (want == "") {
			t.Errorf("%s: exit %d %s %s", line, code, got, errOut)
		}
	}
}

// TestProgramDefaults (H6): a default the program sets is in the help, is
// sent, and gives way to what is typed; in both ways to set it.
func TestProgramDefaults(t *testing.T) {
	cfg := folder(t, map[string]string{"main_program.go": "//go:build ignore\n\npackage main\n"})
	schema := `enum K { A B } type Query { f(i: Int = 20, x: Float, b: Boolean, k: K, s: String, l: [String!], need: ID!): Int }`
	if err := os.WriteFile(cfg.Schema[0], []byte(schema), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cligen.Generate(cfg, edit(func(g *cligen.Graph) { g.Op("f").Command = "f" })); err != nil {
		t.Fatal(err)
	}
	main := `package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	port "github.com/ubgo/gqlkit/gqlkit-commands/` + filepath.Base(cfg.Output) + `"
)

func main() {
	for _, way := range []string{"value", "set"} {
		for _, args := range [][]string{{"f", "--dry-run"}, {"f", "--dry-run", "--i=1", "--l=z", "--k=a"}, {"f", "--help"}} {
			root := &cobra.Command{Use: "x"}
			app := &commands.App{Stderr: os.Stdout}
			port.AddTo(root, app)
			f, _, _ := root.Find([]string{"f"})
			for name, v := range map[string]string{"i": "50", "x": "1.5", "b": "true", "k": "B", "s": "t", "l": "a,b", "need": "n"} {
				if way == "value" {
					_ = f.Flags().Lookup(name).Value.Set(v)
				} else {
					_ = f.Flags().Set(name, v)
				}
			}
			fmt.Println(way, app.Run(root, args))
		}
	}
}
`
	if err := errors.Join(os.Mkdir(filepath.Join(cfg.Output, "main"), 0o755), os.WriteFile(filepath.Join(cfg.Output, "main", "main.go"), []byte(main), 0o600)); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("go", "run", "./"+filepath.Join(cfg.Output, "main")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, b)
	}
	out := string(b)
	if n := strings.Count(out, `"variables":{"b":true,"i":50,"k":"B","l":["a","b"],"need":"n","s":"t","x":1.5}`); n != 2 {
		t.Errorf("the defaults are sent %d times of 2", n)
	}
	if n := strings.Count(out, `"variables":{"b":true,"i":1,"k":"A","l":["z"],"need":"n","s":"t","x":1.5}`); n != 2 {
		t.Errorf("what is typed wins %d times of 2", n)
	}
	if strings.Count(out, "(default 50)") != 2 || strings.Contains(out, "left out: 20") {
		t.Error("the help")
	}
	if t.Failed() {
		t.Log(out)
	}
}

// TestAddress (M1): an address that is empty is called that.
func TestAddress(t *testing.T) {
	for _, url := range []string{"", " ", "host/graphql", "http://"} {
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(url), nil }}
		if _, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }", Answer: "a"}); err == nil || len(err.Error()) > 160 || strings.Count(err.Error(), "the address") > 1 {
			t.Errorf("%q: %v", url, err)
		}
	}
}

// TestWrongWords (M2, M13): a wrong word is exit 2 and called that, with
// flags beside it, --help too, at every level.
func TestWrongWords(t *testing.T) {
	for _, line := range []string{"nope", "nope --n 5", "g nope", "g nope --n 5", "g --n 5 nope", "g nope --help", "g --help nope", "nope --help", "own nope", "own nope --help", "own deep nope --x", "g a nope", "completion nope --help"} {
		var errOut, out strings.Builder
		root := &cobra.Command{Use: "x"}
		commands.Add(root, "g a", &cobra.Command{Use: "a", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { return nil }})
		own := &cobra.Command{Use: "own", Run: func(*cobra.Command, []string) {}}
		deep := &cobra.Command{Use: "deep"}
		deep.AddCommand(&cobra.Command{Use: "b", Run: func(*cobra.Command, []string) {}})
		own.AddCommand(deep)
		root.AddCommand(own)
		if code := (&commands.App{Stdout: &out, Stderr: &errOut}).Run(root, strings.Fields(line)); code != 2 || !strings.Contains(errOut.String(), "no such command") || strings.Contains(errOut.String(), "nope") {
			t.Errorf("%s: exit %d %s", line, code, errOut.String())
		}
	}
	for _, args := range [][]string{{""}, {"-"}, {"g", ""}, {"g", "-"}} {
		root := &cobra.Command{Use: "x"}
		commands.Add(root, "g a", &cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error { return nil }})
		if code := (&commands.App{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}).Run(root, args); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
	for _, line := range []string{"", "--help", "g", "g --help", "g a", "g a --help", "help", "help g", "help g a", "own"} {
		root := &cobra.Command{Use: "x"}
		commands.Add(root, "g a", &cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error { return nil }})
		own := &cobra.Command{Use: "own", Run: func(*cobra.Command, []string) {}}
		own.AddCommand(&cobra.Command{Use: "b", Run: func(*cobra.Command, []string) {}})
		root.AddCommand(own)
		if code := (&commands.App{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}).Run(root, strings.Fields(line)); code != 0 {
			t.Errorf("%q: exit %d", line, code)
		}
	}
}

// TestExitTwo (M11): no server's code can be mapped to 2.
func TestExitTwo(t *testing.T) {
	for code, ok := range map[string]bool{"not_found": false, "http_404": false, commands.CodeError: false, commands.CodeUnavailable: false, commands.CodeUsage: true, commands.CodeConfirm: true} {
		if got := panics(func() { (&commands.App{ExitCodes: map[string]int{code: 2}}).Run(words("a"), []string{"a"}) }); got == ok {
			t.Errorf("%s: refused %v", code, got)
		}
	}
}

// TestDryRunOnce (M12): the same request is printed once, another one again.
func TestDryRunOnce(t *testing.T) {
	code, out, _ := program(func(cmd *cobra.Command) { commands.DryRunFlag(cmd.Flags()) }, func(app *commands.App, cmd *cobra.Command) error {
		_, err := app.Send(cmd, commands.Request{Document: "{ a }"})
		if err != nil {
			_, err = app.Send(cmd, commands.Request{Document: "{ a }"})
		}
		_, _ = app.Send(cmd, commands.Request{Document: "{ b }"})
		return err
	}, "g", "a", "--dry-run")
	if code != 0 || strings.Count(out, "{ a }") != 1 || strings.Count(out, "{ b }") != 1 {
		t.Errorf("exit %d %s", code, out)
	}
}

// TestStreams (M14): the App's streams can be used in a command as they are.
func TestStreams(t *testing.T) {
	app := &commands.App{}
	root := &cobra.Command{Use: "x"}
	root.AddCommand(&cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error {
		if app.Stdin == nil || app.Stdout == nil || app.Stderr == nil || app.IsTerminal == nil {
			t.Error("nil")
		}
		_ = app.IsTerminal(app.Stdout)
		return nil
	}})
	app.Run(root, []string{"a"})
}

// TestWording (L2, L3, L8): messages as meant.
func TestWording(t *testing.T) {
	usage := commands.Usage // by a variable, since vet warns of the first line
	if err := usage("100% of it"); err.Error() != "100% of it" {
		t.Error(err)
	}
	if err := commands.Usage("%d of %s", 1, "x"); err.Error() != "1 of x" {
		t.Error(err)
	}
	if _, _, errOut := program(func(cmd *cobra.Command) { cmd.Flags().Bool("b", false, "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--b=maybe"); !strings.Contains(errOut, "--b: write true or false") {
		t.Error(errOut)
	}
	_, _, errOut := program(nothing, func(app *commands.App, cmd *cobra.Command) error {
		_, err := app.Send(cmd, commands.Request{Document: "{ a }", Variables: map[string]any{"f": func() {}}})
		return err
	}, "g", "a")
	if !strings.Contains(errOut, `"code":"error"`) {
		t.Error(errOut)
	}
}

// TestPagedArgument (L5): a value that is no object is refused by the name of
// the argument: when a function filled it, there is no flag to name.
func TestPagedArgument(t *testing.T) {
	for _, all := range []bool{false, true} {
		for _, v := range []any{"text", 7, []string{"a"}, json.RawMessage(`[1]`)} {
			err := pagingrun.Check(&all, "list", "list-json", false)(commands.Request{Variables: map[string]any{"list": v}})
			if err == nil || !strings.HasPrefix(err.Error(), "list must be") {
				t.Errorf("%v: %v", v, err)
			}
		}
	}
}
