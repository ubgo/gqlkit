package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// Shell completion offers an enum flag's values and -o's formats. v0.1.2
// offered nothing (cobra's hidden __complete printed only the directive).
func TestCompletionOffersChoicesAndFormats(t *testing.T) {
	t.Parallel()
	list := genList(t, `enum Color { RED GREEN } type W { id: ID! } type Query { widgets(color: Color): [W!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	e := newEnv(t, list)
	r := e.run("", "__complete", "widget", "list", "--color", "")
	if !strings.Contains(r.stdout, "RED\n") || !strings.Contains(r.stdout, "GREEN\n") {
		t.Errorf("completion of --color: %q", r.stdout)
	}
	r = e.run("", "__complete", "widget", "list", "-o", "")
	for _, f := range []string{"json\n", "table\n"} {
		if !strings.Contains(r.stdout, f) {
			t.Errorf("completion of -o lacks %q: %q", f, r.stdout)
		}
	}
}

// cobra keeps flag completion functions in one map for the whole process,
// keyed by the flag, and never lets go of them; a flag's value points into
// the mounted app, so registering at Mount kept every app ever mounted.
// Tests and the fuzz workers mount thousands, and the fuzz runs ran out of
// memory. Values are registered only for a completion request.
func TestCompletionRegistersOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	list := genList(t, `enum Color { RED GREEN } type W { id: ID! } type Query { widgets(color: Color): [W!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	e := newEnv(t, list)
	var app *App
	e.setup = func(a *App) { app = a }
	if r := e.run("", "widget", "list", "--dry-run"); r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	cmd, _, err := app.Root().Find([]string{"widget", "list"})
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"color", "output"} {
		if _, kept := cmd.GetFlagCompletionFunc(flag); kept {
			t.Errorf("--%s's completion was registered by a run that did not ask for completion", flag)
		}
	}
}

// Every flag completion goes through registerCompletion, which only a
// completion request calls (completeValues, noFileCompletion), so none is
// registered with cobra at Mount.
func TestCompletionOnlyThroughCompleteValues(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		calls += strings.Count(string(src), ".RegisterFlagCompletionFunc(")
	}
	if calls != 1 {
		t.Errorf("RegisterFlagCompletionFunc is called %d times; call it only in registerCompletion", calls)
	}
}

// TestCompletionOffersAWordsChoices: a word that takes an enum, or the
// Choices a hook set, completes to them as its flag does, at each place
// and for each further word of a list, and never to file names.
func TestCompletionOffersAWordsChoices(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `enum Color { RED BLUE } type W { id: ID! }
type Query { widget(id: ID!, color: Color, level: Int, tags: [Color!]): W }`, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			c := m.Field("widget")
			c.Arg("level").Choices = []string{"1", "2"}
			if err := m.Positional(c, "id", "color", "level", "tags"); err != nil {
				return err
			}
			for _, a := range c.Args {
				a.Flag = a.Name
			}
			c.Arg("tags").Variadic = true
			return nil
		}))
	e := newEnv(t, list)
	words := func(args ...string) string {
		return e.run("", append([]string{"__complete", "widget", "get"}, args...)...).stdout
	}
	typed := []string{"w1", "RED", "1", "BLUE", "RED"}
	want := map[string]string{"id": ":4\n", "color": "RED\nBLUE\n:4\n", "level": "1\n2\n:4\n", "tags": "RED\nBLUE\n:4\n"} // 4: no file names
	for n, arg := range []string{"id", "color", "level", "tags", "tags"} {
		word, flag := words(append(slices.Clone(typed[:n]), "")...), words("--"+arg, "")
		if word != want[arg] || flag != want[arg] {
			t.Errorf("word %d (%s) completes to %q, its flag to %q, want %q", n+1, arg, word, flag, want[arg])
		}
	}
}
