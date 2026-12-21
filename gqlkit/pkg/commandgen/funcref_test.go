package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TitleCell is a column function for the tests: an exported top-level
// function of an importable package.
func TitleCell(row map[string]any) string { s, _ := row["title"].(string); return strings.ToUpper(s) }

// AlwaysAsk is a confirm condition for the tests.
func AlwaysAsk(map[string]any) bool { return true }

const funcSDL = `type Todo { id: ID! title: String! }
type Query { todos: [Todo!]! }
type Mutation { deleteTodo(id: ID!): Boolean! }`

// TestGoFuncsWrittenAsReferences: a column's Func and a confirm's If are
// written into the generated code as references to the app's functions,
// with their package imported; no jq string is left for them.
func TestGoFuncsWrittenAsReferences(t *testing.T) {
	res, err := gen(t, funcSDL, Hook(named), Hook(func(m *Model) error {
		m.Field("todos").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{
			commandspec.ColumnFromPath("id"), commandspec.ColumnFromFunc("TITLE", TitleCell),
		}}
		m.Field("deleteTodo").Confirm = &commandspec.Confirm{Message: "Delete {id}?", If: AlwaysAsk}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	code := string(res.Files["commands_gen.go"])
	for _, want := range []string{
		`commandgen "github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"`,
		`commandspec.Column{Title: "TITLE", Func: commandgen.TitleCell}`,
		`If: commandgen.AlwaysAsk`,
		`commandspec.Column{Title: "ID", Path: ".id"}`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("generated code lacks %s:\n%s", want, code)
		}
	}
}

type cells struct{}

func (cells) Cell(map[string]any) string { return "" }

func lowerCell(map[string]any) string { return "" }

// TestGoFuncsMustBeNamed: a closure or a method cannot be written into the
// generated code, so Generate fails and says why.
func TestGoFuncsMustBeNamed(t *testing.T) {
	for name, f := range map[string]commandspec.ColumnFunc{
		"closure":    func(map[string]any) string { return "" },
		"method":     cells{}.Cell,
		"unexported": lowerCell,
	} {
		_, err := gen(t, funcSDL, Hook(named), Hook(func(m *Model) error {
			m.Field("todos").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromFunc("X", f)}}
			return nil
		}))
		if err == nil || !strings.Contains(err.Error(), "exported top-level function") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// TestImportAlias: the alias is the last path element made an identifier.
func TestImportAlias(t *testing.T) {
	for in, want := range map[string]string{
		"example.com/app/columns": "columns", "example.com/my-cols": "my_cols", "example.com/v2": "v2", "example.com/x/9lives": "_lives",
	} {
		if got := importAlias(in); got != want {
			t.Errorf("importAlias(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSameList: lists that differ only in which Go function a column uses
// are different; the same function is the same; other fields compare as
// reflect.DeepEqual does.
func TestSameList(t *testing.T) {
	mk := func(f commandspec.ColumnFunc, title string) *commandspec.List {
		return &commandspec.List{Commands: []*commandspec.Command{{Name: "x", Output: &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromFunc(title, f)}}}}}
	}
	if !SameList(mk(TitleCell, "T"), mk(TitleCell, "T")) {
		t.Error("same function: not the same")
	}
	if SameList(mk(TitleCell, "T"), mk(lowerCell, "T")) {
		t.Error("other function: the same")
	}
	if SameList(mk(TitleCell, "T"), mk(TitleCell, "U")) {
		t.Error("other title: the same")
	}
	if SameList(mk(TitleCell, "T"), mk(nil, "T")) {
		t.Error("nil function: the same")
	}
}
