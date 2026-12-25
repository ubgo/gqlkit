package commands_test

import (
	"encoding/json"
	"errors"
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
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
)

// The findings of the blind test of 2026-12-24 that belong to generating;
// those of a running command are in the examples' tests.

var allExtensions = cligen.Extensions(confirm.Extension(), secret.Extension(), table.Extension(), fill.Extension(), paging.Extension())

const hiveSDL = `
type Hive { id: ID! label: String! }
type Query { hive(id: ID!): Hive ping: String! codes(yard: String): [Hive!]! }
type Mutation { ping: String! deleteHive(id: ID!, reason: String): Hive! }`

func queryFiles(t *testing.T, texts ...string) cligen.Option {
	t.Helper()
	dir := t.TempDir()
	for i, text := range texts {
		if err := os.WriteFile(filepath.Join(dir, string(rune('a'+i))+".graphql"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cligen.QueryFiles(filepath.Join(dir, "*.graphql"))
}

func afterwards(change func(cligen.Files)) cligen.Option {
	return cligen.Hooks(func(next cligen.Generator) cligen.Generator {
		return cligen.GenerateFunc(func(g *cligen.Graph) (cligen.Files, error) {
			files, err := next.Generate(g)
			if err == nil {
				change(files)
			}
			return files, err
		})
	})
}

func TestBlindRefused(t *testing.T) {
	ping := edit(func(g *cligen.Graph) { g.Op("mutation ping").Command = "ping-write" })
	on := func(f func(g *cligen.Graph)) []cligen.Option { return []cligen.Option{ping, edit(f), allExtensions} }
	for _, c := range []struct {
		name string
		opts []cligen.Option
		want string
	}{
		{"5 confirm on an argument", on(func(g *cligen.Graph) { g.Op("deleteHive").Arg("id").Annotate(confirm.Ask("Delete {id}?")) }), "Confirm"},
		{"5 stdin on an operation", on(func(g *cligen.Graph) { g.Op("deleteHive").Annotate(secret.Stdin()) }), "SecretStdin"},
		{"5 fields on an argument", on(func(g *cligen.Graph) { g.Op("deleteHive").Arg("id").Annotate(secret.Fields("label")) }), "SecretFields"},
		{"5 a table on an argument", on(func(g *cligen.Graph) { g.Op("codes").Arg("yard").Annotate(table.Columns("id")) }), "Table"},
		{"5 fill on an operation", on(func(g *cligen.Graph) { g.Op("deleteHive").Annotate(fill.With("X")) }), "Fill"},
		{"5 paging on an argument", on(func(g *cligen.Graph) { g.Op("codes").Arg("yard").Annotate(paging.All(5)) }), "Paged"},
		{"6 fields twice", on(func(g *cligen.Graph) {
			g.Op("codes").Annotate(secret.Fields("id"))
			g.Op("codes").Annotate(secret.Fields("label"))
		}), "already has"},
		{"6 two questions", on(func(g *cligen.Graph) { g.Op("deleteHive").Annotate(confirm.Ask("A?"), confirm.Ask("B?")) }), "already has"},
		{"7 a print of its own ignores -o", append(on(func(g *cligen.Graph) { g.Op("codes").Annotate(table.Columns("id")) }), blocks(`{{ define "command/print/codes" }}return c.app.Print(data){{ end }}`)), "declared and not used: output"},
		{"9 text above the header", []cligen.Option{ping, afterwards(func(f cligen.Files) {
			f["root_gen.go"] = append([]byte("// Licence\n\n"), f["root_gen.go"]...)
		})}, "first line"},
		{"9 a file without the header", []cligen.Option{ping, afterwards(func(f cligen.Files) { f["x.go"] = []byte("package cmdlist\n") })}, "first line"},
		{"9 a file that is no Go", []cligen.Option{ping, afterwards(func(f cligen.Files) { f["x.txt"] = []byte("x") })}, "only Go files"},
		{"9 a file in a folder", []cligen.Option{ping, afterwards(func(f cligen.Files) { f["sub/x.go"] = f["root_gen.go"] })}, "only Go files"},
		{"10 two files for one field", []cligen.Option{ping, queryFiles(t, "{ ping }", "query Two { ping }")}, "two query files"},
		{"10 a file and a Select", []cligen.Option{ping, queryFiles(t, "query($id: ID!) { hive(id: $id) { id } }"), edit(func(g *cligen.Graph) { g.Op("hive").Select("label") })}, "query file"},
		{"10 a file and a block", []cligen.Option{ping, queryFiles(t, "query($id: ID!) { hive(id: $id) { id } }"), blocks(`{{ define "query/hive" }}query($id: ID!) { hive(id: $id) { label } }{{ end }}`)}, "query file"},
		{"12 an operation twice", on(func(g *cligen.Graph) {
			op := *g.Op("hive")
			op.Command = "hives show"
			g.Operations = append(g.Operations, &op)
		}), "twice"},
		{"15 a block for a query and a mutation", []cligen.Option{ping, blocks(`{{ define "command/before/ping" }}println(){{ end }}`)}, "a query and a mutation"},
		{"17 a flag with a space", on(func(g *cligen.Graph) { g.Op("hive").Arg("id").Flag = "user name" }), "no flag name"},
		{"17 an empty flag", on(func(g *cligen.Graph) { g.Op("hive").Arg("id").Flag = "" }), "no flag name"},
		{"17 a command that is a flag", on(func(g *cligen.Graph) { g.Op("hive").Command = "hives --x" }), "no command name"},
		{"17 help", on(func(g *cligen.Graph) { g.Op("hive").Command = "help" }), "cobra's own"},
		{"18 a misspelt block", []cligen.Option{ping, blocks(`{{ define "arg/flags" }}{{ end }}`)}, `"arg/flags"`},
		{"18 a misspelt annotation", []cligen.Option{ping, blocks(`{{ define "command/before+Nope" }}{{ end }}`)}, `"command/before+Nope"`},
		{"an argument's flag that is the table's --json", on(func(g *cligen.Graph) { g.Op("hive").Arg("id").Flag = "json" }), "--json"},
		{"22 a method nobody can write", on(func(g *cligen.Graph) { g.Op("hive").Arg("id").Annotate(fill.With("id")) }), "capital"},
		{"27 no operation", on(func(g *cligen.Graph) { g.Operations = nil }), "no operation"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := renderSDL(t, hiveSDL, c.opts...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestBlindGenerated(t *testing.T) {
	ping := edit(func(g *cligen.Graph) { g.Op("mutation ping").Command = "ping-write" })
	const del = "mutation_delete_hive_gen.go"
	for _, c := range []struct {
		name, sdl string
		opts      []cligen.Option
		file      string
		want      []string
	}{
		{"7 masking stays beside an answer block", hiveSDL, []cligen.Option{ping, allExtensions, edit(func(g *cligen.Graph) { g.Op("codes").Annotate(secret.Fields("label")) }),
			blocks(`{{ define "command/answer/codes" }}println("mine"){{ end }}`)}, "query_codes_gen.go", []string{`println("mine")`, `secretrun.Mask(data, "label")`}},
		{"14 the question stays beside a before block", hiveSDL, []cligen.Option{ping, allExtensions, edit(func(g *cligen.Graph) { g.Op("deleteHive").Annotate(confirm.Ask("Delete {id}?")) }),
			blocks(`{{ define "command/before/deleteHive" }}println("mine"){{ end }}`)}, del, []string{`println("mine")`, "confirmrun.Ask"}},
		{"18 a helper block", hiveSDL, []cligen.Option{ping, blocks(`{{ define "helper" }}println("h"){{ end }}{{ define "command/before/deleteHive" }}{{ template "helper" }}{{ end }}`)}, del, []string{`println("h")`}},
		{"11 a name that starts with _", `type Query { _under(_id: ID!): Int }`, nil, "query__under_gen.go", []string{`flags.String("id"`, `Variables["_id"]`}},
		{"21 two arguments of one Go name", `type Query { f(fooBar: Int, foo_bar: Int): Int }`, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("f").Arg("foo_bar").Flag = "other" })}, "query_f_gen.go", []string{`Variables["fooBar"]`, `Variables["foo_bar"]`}},
		{"25 pascalCase", hiveSDL, []cligen.Option{ping, blocks(`{{ define "file/extra" }}const {{ pascalCase "hivePage" }}, {{ camelCase "HivePage" }} = 1, 2{{ end }}`)}, "extra_gen.go", []string{"HivePage, hivePage"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := renderSDL(t, c.sdl, c.opts...)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range c.want {
				if !strings.Contains(string(files[c.file]), want) {
					t.Errorf("no %s in\n%s", want, files[c.file])
				}
			}
		})
	}
}

// TestBlindStale (28): the file of an operation that is gone is stale too.
func TestBlindStale(t *testing.T) {
	stale, err := cligen.Stale(cligen.Config{Schema: []string{"example/schema.graphql"}, Output: "example/cmdlist"}, edit(func(g *cligen.Graph) {
		g.Operations = slices.DeleteFunc(g.Operations, func(op *cligen.Operation) bool { return op.Name == "ping" })
	}))
	if err != nil || !slices.Contains(stale, "query_ping_gen.go") {
		t.Errorf("%v %v", stale, err)
	}
}

func panics(f func()) (yes bool) {
	defer func() { yes = recover() != nil }()
	f()
	return false
}

// TestBlindProgram: mistakes of the program show when it starts.
func TestBlindProgram(t *testing.T) {
	root := func() *cobra.Command {
		return &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return nil }}
	}
	for _, exit := range []int{-1, 0, 256, 300} { // 20
		if !panics(func() { (&commands.App{ExitCodes: map[string]int{"a": exit}}).Run(root(), nil) }) {
			t.Errorf("exit code %d is taken", exit)
		}
	}
	if !panics(func() { commands.Add(root(), "hives open", &cobra.Command{Use: "close"}) }) { // 23
		t.Error("a command under another name than its path")
	}
	failing := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return commands.Exit(256, "a", "") }}
	if code := (&commands.App{}).Run(failing, nil); code != 1 {
		t.Errorf("Exit(256) ends with %d", code)
	}
}

// The high findings of the second blind test, 2026-12-25 (R2-<number>).

const fleetSDL = `
type Boat { id: ID! key: String }
type Query { ping: String! boats(since: String): [Boat!]! }
type Mutation { setKey(id: ID!, key: String!): Boolean! }`

func TestBlind2Refused(t *testing.T) {
	const run = `request := {{ import "github.com/ubgo/gqlkit/gqlkit-commands" }}.Request{Document: {{ .GoName }}, Answer: {{ go .AnswerKey }}}
		data, err := c.app.Send(cmd, request)
		if err != nil { return err }
		return c.app.Print(data)`
	mask := edit(func(g *cligen.Graph) { g.Op("boats").Args = nil; g.Op("boats").Annotate(secret.Fields("key")) })
	for _, c := range []struct {
		name string
		opts []cligen.Option
		want string
	}{
		{"2 a flag declared under another name", []cligen.Option{blocks(`{{ define "arg/flag/boats.since" }}
			argSince := flags.String("from-date", "", "only since then"){{ end }}`)}, "--since"},
		{"2 the docs' two examples together", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("setKey").Arg("id").Flag = "boat" }), blocks(`{{ define "arg/flag/setKey.id" }}
			argID := flags.StringP("id", "i", "", "the id"){{ end }}`)}, "--boat"},
		{"4b a run of its own for one command", []cligen.Option{allExtensions, mask, blocks(`{{ define "command/run/boats" }}` + run + `{{ end }}`)}, "command/answer+SecretFields"},
		{"4b a run of its own for all", []cligen.Option{allExtensions, mask, edit(func(g *cligen.Graph) { g.Operations = g.Operations[1:2] }), blocks(`{{ define "command/run" }}` + run + `{{ end }}`)}, "command/answer+SecretFields"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := renderSDL(t, fleetSDL, c.opts...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestBlind2Generated(t *testing.T) {
	for _, c := range []struct {
		name       string
		opts       []cligen.Option
		file       string
		want, gone string
	}{
		{"2 a flag declared under its name", []cligen.Option{blocks(`{{ define "arg/flag/boats.since" }}
			argSince := flags.StringP({{ go .Flag }}, "s", "", "only since then"){{ end }}`)}, "query_boats_gen.go", `flags.StringP("since", "s"`, ""},
		{"4a a value of its own stays hidden", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("setKey").Arg("key").Annotate(secret.Stdin()) }),
			blocks(`{{ define "arg/value/setKey.key" }}if *argKey { request.Variables["key"] = "x" }{{ end }}`)}, "mutation_set_key_gen.go", `request.Hidden = append(request.Hidden, "key")`, "secretrun.Read"},
		{"11 an empty block takes --json away", []cligen.Option{allExtensions, blocks(`{{ define "cli/setup/table" }}{{ end }}`)}, "root_gen.go", "AddTo", "JSONFlag"},
		{"11 a block with only a comment", []cligen.Option{allExtensions, edit(func(g *cligen.Graph) { g.Op("setKey").Annotate(confirm.Ask("Set?")) }),
			blocks(`{{ define "command/flags+Confirm" }} {{/* none */}} {{ end }}{{ define "command/before+Confirm" }}
			{{ end }}`)}, "mutation_set_key_gen.go", "c.app.Send", "Ask"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := renderSDL(t, fleetSDL, c.opts...)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(files[c.file]); !strings.Contains(got, c.want) || c.gone != "" && strings.Contains(got, c.gone) {
				t.Errorf("%s", got)
			}
		})
	}
}

// TestBlind2OwnFile (6): a file written by hand is never overwritten.
func TestBlind2OwnFile(t *testing.T) {
	dir, err := os.MkdirTemp(".", "owntest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	const mine = "package fleet\n\nfunc Mine() string { return \"by hand\" }\n"
	own, schema := filepath.Join(dir, "fleet_gen.go"), filepath.Join(dir, "s.graphql")
	if errors.Join(os.WriteFile(own, []byte(mine), 0o600), os.WriteFile(schema, []byte(fleetSDL), 0o600)) != nil {
		t.Fatal("no files")
	}
	err = cligen.Generate(cligen.Config{Schema: []string{schema}, Output: dir, Package: "fleet"}, blocks(`{{ define "file/fleet" }}var Fleet = 1{{ end }}`))
	if have, _ := os.ReadFile(own); err == nil || !strings.Contains(err.Error(), "fleet_gen.go") || string(have) != mine {
		t.Errorf("%v\n%s", err, have)
	}
}

// TestBlind2RootFlag (3): the root's --user may come after AddTo; it is still
// not the command's.
func TestBlind2RootFlag(t *testing.T) {
	program := func(after func(root *cobra.Command)) func() {
		return func() {
			root := &cobra.Command{Use: "x"}
			cmd := &cobra.Command{Use: "sink", RunE: func(*cobra.Command, []string) error { return nil }}
			cmd.Flags().String("user", "", "")
			commands.Add(root, "boats sink", cmd)
			after(root)
			app := &commands.App{}
			app.Run(root, []string{"boats", "sink"})
			app.Run(root, []string{"boats", "sink"})
		}
	}
	if !panics(program(func(root *cobra.Command) { root.PersistentFlags().String("user", "", "") })) {
		t.Error("the two flags are confused")
	}
	if panics(program(func(root *cobra.Command) { root.PersistentFlags().String("host", "", "") })) {
		t.Error("a flag of another name is refused")
	}
}

// TestBlind2EmptyMessage (7): only Exit is silent.
func TestBlind2EmptyMessage(t *testing.T) {
	var errOut strings.Builder
	root := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return errors.New("") }}
	code := (&commands.App{Stderr: &errOut}).Run(root, []string{})
	var line commands.Error
	if err := json.Unmarshal([]byte(errOut.String()), &line); err != nil || code != 1 || line.Message == "" {
		t.Errorf("exit %d %q", code, errOut.String())
	}
}
