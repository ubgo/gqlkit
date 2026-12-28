package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/describe/describerun"
	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

var update = flag.Bool("update", false, "write testdata/describe.golden.json anew")

// describe runs describe with words, and reads what it printed.
func describe(t *testing.T, words ...string) (describerun.Description, fake.Result) {
	t.Helper()
	r := fake.New(t, nil).Run(run, false, "", append([]string{"describe"}, words...)...)
	var d describerun.Description
	if r.Code == 0 {
		if err := json.Unmarshal([]byte(r.Out), &d); err != nil {
			t.Fatalf("%v: %s", err, r.Out)
		}
	}
	return d, r
}

// TestGolden: the whole description, byte for byte; go test -update writes it
// anew. Two runs print the same.
func TestGolden(t *testing.T) {
	_, r := describe(t)
	if _, again := describe(t); r.Code != 0 || r.Err != "" || again.Out != r.Out {
		t.Fatalf("exit %d %s, or two runs differ", r.Code, r.Err)
	}
	if strings.Count(r.Out, "\n") != 1 {
		t.Errorf("in a pipe it is one line: %q", r.Out)
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, []byte(r.Out), "", "  "); err != nil {
		t.Fatal(err)
	}
	const golden = "testdata/describe.golden.json"
	if *update {
		if err := os.WriteFile(golden, indented.Bytes(), 0o644); err != nil { //nolint:gosec // a test's file
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil || !bytes.Equal(want, indented.Bytes()) {
		t.Errorf("not as %s (go test -update writes it, read the difference): %v\n%s", golden, err, indented.String())
	}
}

// TestEveryCommand: every query and mutation of the schema is a command with
// its operation, and every command that runs is described, the program's own
// too. They are sorted by path, and the flags of each by name.
func TestEveryCommand(t *testing.T) {
	sdl, err := os.ReadFile("schema.graphql")
	if err != nil {
		t.Fatal(err)
	}
	schema := gqlparser.MustLoadSchema(&ast.Source{Name: "schema.graphql", Input: string(sdl)})
	d, r := describe(t)
	if r.Code != 0 {
		t.Fatal(r.Err)
	}
	operations := map[string]string{}
	var paths []string
	for _, c := range d.Commands {
		operations[c.Kind+" "+c.Operation] = c.Path
		paths = append(paths, c.Path)
		if !slices.IsSortedFunc(c.Flags, func(a, b describerun.Flag) int { return strings.Compare(a.Name, b.Name) }) {
			t.Errorf("%s: the flags are not sorted", c.Path)
		}
	}
	if !slices.IsSorted(paths) {
		t.Errorf("not sorted: %v", paths)
	}
	for kind, def := range map[string]*ast.Definition{"query": schema.Query, "mutation": schema.Mutation} {
		for _, f := range def.Fields {
			if !strings.HasPrefix(f.Name, "__") && operations[kind+" "+f.Name] == "" {
				t.Errorf("%s %s is not described", kind, f.Name)
			}
		}
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if path := strings.TrimPrefix(sub.CommandPath(), "acme "); sub.Runnable() && path != "describe" && !slices.Contains(paths, path) {
				t.Errorf("the command %q is not described", path)
			}
			walk(sub)
		}
	}
	walk(newRoot(&commands.App{}))
	if !slices.Contains(paths, "version") || slices.Contains(paths, "describe") || slices.Contains(paths, "help") {
		t.Errorf("the program's own commands: %v", paths)
	}
}

// TestMarks: what a command takes beside plain flags is said on the flag and
// the command.
func TestMarks(t *testing.T) {
	d, _ := describe(t)
	find := func(path, name string) (describerun.Command, describerun.Flag) {
		i := slices.IndexFunc(d.Commands, func(c describerun.Command) bool { return c.Path == path })
		if i < 0 {
			t.Fatalf("no command %q", path)
		}
		c := d.Commands[i]
		j := slices.IndexFunc(c.Flags, func(f describerun.Flag) bool { return f.Name == name })
		if j < 0 {
			t.Fatalf("%s: no flag --%s", path, name)
		}
		return c, c.Flags[j]
	}
	for _, c := range []struct {
		path, flag string
		want       describerun.Flag
		confirm    bool
	}{
		{"pages create", "markdown", describerun.Flag{Argument: "markdown", GraphQLType: "String!", Required: true, File: "@path", Stdin: "-"}, false},
		{"pages list", "query-json", describerun.Flag{Argument: "query", GraphQLType: "PageQuery", File: "@path", Stdin: "@/dev/stdin"}, false},
		{"pages list", "limit", describerun.Flag{Argument: "limit", GraphQLType: "Int", SchemaValue: "20"}, false},
		{"pages list", "kind", describerun.Flag{Argument: "kind", GraphQLType: "Kind", Enum: []string{"APP", "GROUP"}}, false},
		{"pins set", "pin-stdin", describerun.Flag{Argument: "pin", GraphQLType: "String!", Required: true, Stdin: "--pin-stdin", Secret: true}, false},
		{"pages delete", "yes", describerun.Flag{}, true},
		{"version", "short", describerun.Flag{}, false},
	} {
		cmd, f := find(c.path, c.flag)
		got := describerun.Flag{Argument: f.Argument, GraphQLType: f.GraphQLType, Required: f.Required, SchemaValue: f.SchemaValue, Enum: f.Enum, File: f.File, Stdin: f.Stdin, Secret: f.Secret}
		if !equal(got, c.want) || cmd.Confirm != c.confirm || cmd.DryRun == (c.path == "version") {
			t.Errorf("%s --%s: %+v, confirm %v, dry run %v", c.path, c.flag, f, cmd.Confirm, cmd.DryRun)
		}
	}
	if len(d.Flags) != 1 || d.Flags[0].Name != "profile" || d.Flags[0].Default != "default" || d.ExitCodes["not_found"] != 5 || d.ExitCodes["usage"] != 2 {
		t.Errorf("the root's flags and the exit codes: %+v %v", d.Flags, d.ExitCodes)
	}
}

func equal(a, b describerun.Flag) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}

// TestOne: words name one command, or a group's commands; others are wrong use.
func TestOne(t *testing.T) {
	for words, want := range map[string][]string{
		"pages create":   {"pages create"},
		"pages":          {"pages create", "pages delete", "pages get", "pages list"},
		"version":        {"version"},
		"pages cre":      nil,
		"nope":           nil,
		"pages create x": nil,
	} {
		d, r := describe(t, strings.Fields(words)...)
		var paths []string
		for _, c := range d.Commands {
			paths = append(paths, c.Path)
		}
		if want == nil && (r.Code != 2 || !strings.Contains(r.Err, `"code":"usage"`) || r.Out != "") || want != nil && (r.Code != 0 || !slices.Equal(paths, want)) {
			t.Errorf("describe %s: exit %d %v %s", words, r.Code, paths, r.Err)
		}
	}
}
