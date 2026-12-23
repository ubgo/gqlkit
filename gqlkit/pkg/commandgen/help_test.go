package commandgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// helpSDL: setNote documents one argument and not the others; widgets has
// a documented operation and argument.
const helpSDL = `
type Widget { id: ID! name: String! }
type Query {
  "List widgets."
  widgets("Only widgets whose name starts with this." prefix: String): [Widget!]!
}
type Mutation {
  "Set a widget's note."
  setNote(id: ID!, note: String, "Hide the note from lists." private: Boolean, token: String): Widget!
}
`

func helpBuild(t *testing.T, opts ...Option) (*Result, error) {
	t.Helper()
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(schema, []byte(helpSDL), 0o644); err != nil {
		t.Fatal(err)
	}
	return Build(Config{Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist", Naming: Naming{Command: GroupVerb()}}, opts...)
}

// TestRequireHelp: with RequireHelp, generation fails naming every visible
// flag, positional argument and custom flag with no help, and nothing the
// person never sees (a filled argument, a secret's runner-written flag, a
// hidden command). Without it the same schema generates, and MissingHelp
// reports the same list.
func TestRequireHelp(t *testing.T) {
	hook := Hook(func(m *Model) error {
		c := m.Field("setNote")
		if err := m.Positional(c, "id"); err != nil {
			return err
		}
		c.Arg("token").Secret = true
		m.Add(&commandspec.Command{Name: "widget sync", Kind: commandspec.KindCustom, Summary: "Sync widgets",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
				"force": {Type: commandspec.CustomFlagBool}, "dry": {Type: commandspec.CustomFlagBool, Doc: "Show only"}}}})
		m.Add(&commandspec.Command{Name: "widget hidden", Kind: commandspec.KindCustom, Summary: "", Hidden: true,
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	})
	want := []string{
		"note: the group has no summary",
		"note set: argument ID has no help",
		"note set: --note has no help",
		"widget: the group has no summary",
		"widget sync: --force has no help",
	}

	res, err := helpBuild(t, hook)
	if err != nil {
		t.Fatalf("without RequireHelp: %v", err)
	}
	if got := MissingHelp(res.Model.List); !slices.Equal(got, want) {
		t.Errorf("MissingHelp:\n got %q\nwant %q", got, want)
	}

	_, err = helpBuild(t, hook, RequireHelp())
	if err == nil {
		t.Fatal("RequireHelp: generation passed with flags that have no help")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("RequireHelp error does not name %q:\n%v", w, err)
		}
	}
	for _, never := range []string{"--private", "--prefix", "--token", "widget hidden", "widgets"} {
		if strings.Contains(err.Error(), never+" ") || strings.Contains(err.Error(), never+":") {
			t.Errorf("RequireHelp names %q, which has help or is not shown:\n%v", never, err)
		}
	}

	// Documented in a hook: generation passes.
	docs := Hook(func(m *Model) error {
		c := m.Field("setNote")
		c.Arg("id").Doc, c.Arg("note").Doc = "The widget", "The note text"
		m.Command("widget sync").Custom.Flags["force"].Doc = "Sync even when nothing changed"
		m.GroupSummaries = map[string]string{"note": "Notes on widgets", "widget": "Work with widgets"}
		return nil
	})
	if _, err := helpBuild(t, hook, docs, RequireHelp()); err != nil {
		t.Errorf("RequireHelp with every help set: %v", err)
	}
}
