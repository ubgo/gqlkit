package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// describedCommand is the part of one command's description these tests
// read.
type describedCommand struct {
	Name        string           `json:"name"`
	Kind        string           `json:"kind"`
	Summary     string           `json:"summary"`
	Commands    []string         `json:"commands"`
	Flags       []map[string]any `json:"flags"`
	RunnerFlags []struct {
		Key   string `json:"key"`
		Flag  string `json:"flag"`
		Short string `json:"short"`
	} `json:"runnerFlags"`
}

// describeOneJSON runs describe --json COMMAND on a fresh tree.
func describeOneJSON(t *testing.T, list []byte, flags map[string]FlagName, path ...string) (describedCommand, int, string) {
	t.Helper()
	var out bytes.Buffer
	code := mountTree(t, list, flags, &out).Run(append([]string{"describe", "--json"}, path...))
	var d struct {
		Command describedCommand `json:"command"`
	}
	if code == 0 {
		if err := json.Unmarshal(out.Bytes(), &d); err != nil {
			t.Fatalf("describe --json %v: %v\n%s", path, err, out.String())
		}
	}
	return d.Command, code, out.String()
}

// G11: describe COMMAND refused the runner's own commands (api graphql,
// describe), groups and the app's own commands. Every mounted command is
// described from the cobra tree: its name, summary and flags with their
// help.
func TestDescribeAnyMountedCommand(t *testing.T) {
	t.Parallel()
	list := treeList(t)
	for _, tc := range []struct {
		path        []string
		kind, flag  string
		subcommands []string
	}{
		{[]string{"api", "graphql"}, describeKindBuiltin, "query", nil},
		{[]string{"api"}, describeKindBuiltin, "", []string{"graphql"}},
		{[]string{"describe"}, describeKindBuiltin, "llms", nil},
		{[]string{"login"}, describeKindApp, "", nil},
		{[]string{"key", "add"}, describeKindApp, "", nil},
		{[]string{"yolo"}, describeKindApp, "yearly", nil},
		{[]string{"catalog"}, describeKindGroup, "", []string{"sync"}},
	} {
		d, code, out := describeOneJSON(t, list, nil, tc.path...)
		if code != 0 {
			t.Errorf("describe --json %v: exit %d: %s", tc.path, code, out)
			continue
		}
		if d.Name != strings.Join(tc.path, " ") || d.Kind != tc.kind || d.Summary == "" {
			t.Errorf("describe --json %v: name %q kind %q summary %q", tc.path, d.Name, d.Kind, d.Summary)
		}
		if tc.flag != "" {
			found := false
			for _, f := range d.Flags {
				if f["flag"] == tc.flag && f["doc"] != "" {
					found = true
				}
			}
			if !found {
				t.Errorf("describe --json %v: no --%s with its help in %v", tc.path, tc.flag, d.Flags)
			}
		}
		if strings.Join(d.Commands, " ") != strings.Join(tc.subcommands, " ") {
			t.Errorf("describe --json %v: commands %v, want %v", tc.path, d.Commands, tc.subcommands)
		}
	}
	// A list command keeps its full description.
	if d, code, _ := describeOneJSON(t, list, nil, "item", "list"); code != 0 || d.Kind != commandspec.KindQuery {
		t.Errorf("item list: exit %d kind %q", code, d.Kind)
	}
	if _, code, _ := describeOneJSON(t, list, nil, "no", "such"); code != commandspec.ExitUsage {
		t.Errorf("an unknown command: exit %d, want %d", code, commandspec.ExitUsage)
	}
	// --llms prints the whole page; a command with it is refused, not
	// ignored.
	var out bytes.Buffer
	if code := mountTree(t, list, nil, &out).Run([]string{"describe", "--llms", "item", "list"}); code != commandspec.ExitUsage {
		t.Errorf("describe --llms COMMAND: exit %d, want %d", code, commandspec.ExitUsage)
	} else if !strings.Contains(out.String(), "--llms prints the whole page") {
		t.Errorf("describe --llms COMMAND: %s", out.String())
	}
}

// G8: describe --json did not list a command's runner flags, so a script
// could not see that ping takes no --select (exit 2). Each command lists
// the runner flags it takes as they are mounted: renamed, short forms, the
// clash name. TestScopeClaimsMatchTheWholeTree checks every command's list
// against cobra; this pins the form.
func TestDescribeListsRunnerFlags(t *testing.T) {
	t.Parallel()
	list := treeList(t)
	flags := map[string]FlagName{commandspec.FlagYes: {Name: "force", Short: "f"}, commandspec.FlagJSON: {Off: true}}
	d, code, out := describeOneJSON(t, list, flags, "item", "remove")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	got := map[string]string{}
	for _, f := range d.RunnerFlags {
		got[f.Key] = commandspec.ShowFlag(f.Flag, f.Short)
	}
	if got[commandspec.FlagYes] != "-f, --force" || got[commandspec.FlagOutput] != "-o, --output" || got[commandspec.FlagDryRun] != "--dry-run" {
		t.Errorf("item remove runner flags %v", got)
	}
	if _, ok := got[commandspec.FlagJSON]; ok {
		t.Errorf("--json is off and listed: %v", got)
	}
	if _, ok := got[commandspec.FlagAll]; ok {
		t.Errorf("item remove is not paged and lists --all: %v", got)
	}
}

// B13: describe's help promised a machine-readable form with --json, so a
// plain describe read as one for people, yet both printed the same JSON;
// and `describe --json --llms` printed the llms page as if --json were not
// there. Help says JSON is the default (indented on a terminal), and two
// flags of a built-in that each choose what is printed or read are a usage
// error together, never one of them silently.
func TestBuiltinsRefuseFlagsThatExcludeEachOther(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	dir := t.TempDir()
	doc := filepath.Join(dir, "op.graphql")
	if err := os.WriteFile(doc, []byte("query { me { id } }"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"describe", "--json", "--llms"},
		{"api", "graphql", "--query", "query { me { id } }", "--file", doc},
		// The output flags of api graphql and every generated command:
		// --json is -o json, so another -o beside it is a contradiction.
		{"api", "graphql", "--query", "query { me { id } }", "--json", "-o", "yaml"},
		{"order", "get", "o_1", "--json", "-o", "table"},
	} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage || r.stdout != "" {
			t.Errorf("%v: exit %d, stdout %q", args, r.code, r.stdout)
			continue
		}
		if el := r.errLine(t); el.Code != commandspec.CodeUsage {
			t.Errorf("%v: error %+v", args, el)
		}
	}
	if e.sent != 0 {
		t.Errorf("%d requests sent", e.sent)
	}
	r := e.run("", "describe", "--help")
	if !strings.Contains(r.stdout, "JSON by default") {
		t.Errorf("describe --help does not say JSON is the default:\n%s", r.stdout)
	}
}

// B17: describe of a bare group (which runs its list command) built its
// flags from cobra's flag set: an enum or time flag was "type": "string",
// with no arg, kind, choices or forms, so an agent reading the group saw
// other flags than the command it runs. The group's flags are the same
// objects as the command's own describe, from the one builder; a group
// takes no words, so none is marked positional there.
func TestGroupDescribesTheListCommandsFlags(t *testing.T) {
	t.Parallel()
	const sdl = `scalar Time
enum Role { ADMIN MEMBER }
type User { id: ID! name: String! }
type Query { users(role: Role, createdAfter: Time, tags: [String!], limit: Int, output: String): [User!]! user(id: ID!): User }`
	list := genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"Time": commandspec.ArgTime}, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error {
		m.Field("users").Arg("createdAfter").Flag = "since"
		m.Field("users").Arg("role").Positional = 1
		return nil
	}))
	e := newEnv(t, list)
	describe := func(path ...string) []map[string]any {
		r := e.run("", append([]string{"describe", "--json"}, path...)...)
		var d struct {
			Command describedCommand `json:"command"`
		}
		if r.code != 0 || json.Unmarshal([]byte(r.stdout), &d) != nil {
			t.Fatalf("describe %v: exit %d %s %s", path, r.code, r.stdout, r.stderr)
		}
		return d.Command.Flags
	}
	cmd, group := describe("user", "list"), describe("user")
	for _, f := range cmd {
		delete(f, "positional")
	}
	want, _ := json.Marshal(cmd)
	got, _ := json.Marshal(group)
	if string(got) != string(want) {
		t.Errorf("group flags differ from the command's:\n got %s\nwant %s", got, want)
	}
	for _, f := range group {
		if f["flag"] == "since" && (f["kind"] != commandspec.ArgTime || f["forms"] == nil) {
			t.Errorf("since: %v", f)
		}
	}
}
