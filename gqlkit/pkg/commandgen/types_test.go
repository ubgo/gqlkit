package commandgen

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// commandsStub stands for the types of the library that types_gen.go names.
const commandsStub = `package commands

type (
	ID     string
	Time   struct{ s string }
	Date   struct{ s string }
	Secret struct{ s string }
	Opt[T any] struct {
		set bool
		v   *T
	}
)
`

// schemaSets are the schemas every generated file is compiled for.
func schemaSets(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, pattern := range []string{"testdata/*/*.graphql", "testdata/corpus/*/*.graphql"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			name := filepath.Base(filepath.Dir(f))
			out[name] = append(out[name], f)
		}
	}
	return out
}

// TestTypesCompile builds types_gen.go of every schema, with both ways of
// naming commands, in one temporary module.
func TestTypesCompile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("go.mod", "module "+commandsPath+"\n\ngo 1.25\n")
	put("commands.go", commandsStub)
	for name, files := range schemaSets(t) {
		schema, err := loadSchema(files)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for as, naming := range map[string]Naming{"plain": {}, "grouped": {Command: GroupVerb()}} {
			g := newGenerator(schema, Config{Naming: naming, InputObjects: InputObjects{Flatten: commandspec.Ptr(2)}}, &options{})
			if _, err := g.build("list"); err != nil {
				t.Errorf("%s %s: %v", name, as, err)
				continue
			}
			b, err := g.settled.typesFile().source()
			if err != nil {
				t.Errorf("%s %s: %v", name, as, err)
				continue
			}
			for _, bad := range []string{" any", "interface{}", "map[string]"} {
				if bytes.Contains(b, []byte(bad)) {
					t.Errorf("%s %s: the types hold %q", name, as, bad)
				}
			}
			put(filepath.Join(as, strings.ReplaceAll(name, "-", ""), typesFile), string(b))
		}
	}
	cmd := exec.CommandContext(t.Context(), "go", "vet", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("go vet: %v\n%.3000s", err, out)
	}
}

// TestTypes shows the types of one command of each shape.
func TestTypes(t *testing.T) {
	t.Parallel()
	m, err := front(t, frontSDL, scalars(), Hook(func(m *Model) error {
		m.Secrets.Fields = []string{"Widget.token"}
		m.Field("createWidget").Arg("input.key").Secret = true
		m.Field("deleteWidget").Confirm = &commandspec.Confirm{If: "Risky"}
		m.Field("widgets").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromFunc("A", "Cell")}}
		return steps(m.Page(m.Field("widgets"), offsets()), m.FillAll("workspaceId", "WorkspaceID"),
			m.Document("Names", "query($id: ID!) { widget(id: $id, workspaceId: \"w\") { name } names }"))
	}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.g.settled.typesFile().source()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(b)), " ")
	for _, want := range []string{
		`type Color string`, `ColorRed Color = "RED"`, `CaseLow Case = "low"`, `Case_LOW Case = "LOW"`,
		"type WidgetInput struct { Name string `json:\"name\"` WorkspaceID commands.ID `json:\"workspaceId\"` Color commands.Opt[Color] `json:\"color,omitzero\"` // default RED",
		"Key commands.Opt[commands.Secret] `json:\"key,omitzero\"`",
		"type WidgetListVars struct { WorkspaceID commands.ID `json:\"workspaceId\"` Color *Color `json:\"color,omitzero\"` Limit *int",
		"Tags []string `json:\"tags,omitzero\"` Since *commands.Time",
		"type WidgetListResult struct { Rows []WidgetListRow `json:\"rows\"` Total int",
		"type WidgetListRow struct { ID commands.ID `json:\"id\"` Name string `json:\"name\"` Color *Color `json:\"color\"` Token commands.Secret",
		"Owner *WidgetListRowOwner `json:\"owner\"`",
		"type WidgetDeleteArgs struct { ID commands.ID `json:\"id\"` Note *string",
		"type NamesVars struct { ID commands.ID", "type NamesResult struct { Widget *NamesResultWidget `json:\"widget\"` Names []string",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("types_gen.go lacks %s", want)
		}
	}
	if t.Failed() {
		t.Logf("%s", b)
	}
	code := map[string]string{}
	for _, f := range m.g.settled.code {
		code[f.name] = f.goType
	}
	for name, want := range map[string]string{
		"WorkspaceID": "func(*commands.Ctx) (commands.ID, error)", "Risky": "func(WidgetDeleteArgs) bool", "Cell": "func(WidgetListRow) string",
	} {
		if code[name] != want {
			t.Errorf("Code.%s is %q, want %q", name, code[name], want)
		}
	}
}
