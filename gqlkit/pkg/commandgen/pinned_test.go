package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// P25: a name a hook gives is the hook's, also where it is the one the field has
// by itself, and wins against a default one whatever stands first.
func TestAPinnedNameWins(t *testing.T) {
	t.Parallel()
	const todos = `deleteTodos(id: ID, olderThan: Int): Int!`
	const todo = `deleteTodo(id: ID!): Boolean!`
	pins := map[string]func(m *Model) error{
		"Rename":  func(m *Model) error { return m.Rename("deleteTodo", "todo delete") },
		"Name":    func(m *Model) error { m.Mutation("deleteTodo").Name = "todo delete"; return nil },
		"a space": func(m *Model) error { m.Mutation("deleteTodo").Name = "todo  delete"; return nil },
		"found by its name, then copied": func(m *Model) error {
			_, err := m.Copy(m.Field("deleteTodo"), "todo delete")
			return steps(err, m.Rename("deleteTodo", "todo drop"))
		},
	}
	for name, pin := range pins {
		for _, fields := range []string{todos + " " + todo, todo + " " + todos} {
			m, err := gen(t, "type Query { a: Int } type Mutation { "+fields+" }", Hook(pin))
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if c := m.Command("todo delete"); c == nil || c.Field != "deleteTodo" {
				t.Errorf("%s, with %s: todo delete is %+v", name, fields, c)
			}
		}
		if _, err := gen(t, "type Query { a: Int } type Mutation { "+todos+" "+todo+" }", Hook(both(pin, func(m *Model) error { return m.Rename("deleteTodos", "todo delete") }))); err == nil || !strings.Contains(err.Error(), `command "todo delete" is given by both`) {
			t.Errorf("%s: two commands pinned to one name: %v", name, err)
		}
	}
	// The name of the field itself, and a Naming function that gives it as it is.
	for _, naming := range []func(op *Operation) string{nil, func(op *Operation) string { return op.Name }} {
		m, err := front(t, `type Query { wipe: Int } type Mutation { wipe: Int }`, Config{Naming: Naming{Command: naming}}, Hook(func(m *Model) error {
			m.Mutation("wipe").Name = m.Mutation("wipe").Field
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		if c := m.Command("wipe"); c.Kind != commandspec.KindMutation {
			t.Errorf("wipe is the %s", c.Kind)
		}
	}
	// A hook that only reads a name, or writes it back, pins nothing.
	if _, err := gen(t, "type Query { a: Int } type Mutation { "+todos+" "+todo+" }", Hook(func(m *Model) error {
		for _, c := range m.Commands {
			c.Name = strings.TrimSpace(c.Name)
		}
		return nil
	})); err != nil {
		t.Error(err)
	}
}

// regenerate builds two schemas and compares the second with what the first
// wrote.
func regenerate(t *testing.T, before, after string, hook, later func(*Model) error) error {
	t.Helper()
	dir := t.TempDir()
	build := func(sdl string, hook func(*Model) error) *Result {
		schema := filepath.Join(dir, "schema.graphql")
		if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := scalarless()
		cfg.Schema, cfg.Package = []string{schema}, "list"
		res, err := Build(cfg, Hook(named), Hook(hook))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if err := build(before, hook).write(dir); err != nil {
		t.Fatal(err)
	}
	return build(after, later).checkMeanings(dir)
}

// A command's name is what a script types first: one that would call another
// field while its own is still there fails.
func TestACommandKeepsItsField(t *testing.T) {
	t.Parallel()
	const one = `type Query { a: Int %q } type Mutation { %m deleteTodo(id: ID!): Boolean! }`
	sdl := func(query, mutation string) string {
		return strings.NewReplacer("%q", query, "%m", mutation).Replace(one)
	}
	pin := func(m *Model) error { return m.Rename("deleteTodo", "todo delete") }
	pinOther := func(m *Model) error { return m.Rename("deleteTodos", "todo delete") }
	for name, tc := range map[string]struct {
		before, after string
		hook, later   func(*Model) error
		want          string
	}{
		"the same":            {sdl("", ""), sdl("", ""), noHook, noHook, ""},
		"a new one takes it":  {sdl("", ""), sdl("", "deleteTodos: Int"), noHook, noHook, `the command "todo delete" was mutation deleteTodo and would be mutation deleteTodos`},
		"pinned":              {sdl("", ""), sdl("", "deleteTodos: Int"), pin, pin, ""},
		"pinned now":          {sdl("", ""), sdl("", "deleteTodos: Int"), noHook, pinOther, ""},
		"a query takes it":    {sdl("", ""), sdl("deleteTodo: Int", ""), noHook, noHook, `the command "todo delete" was mutation deleteTodo and would be query deleteTodo`},
		"the old one is gone": {sdl("", ""), `type Query { a: Int } type Mutation { deleteTodos: Int }`, noHook, noHook, ""},
	} {
		err := regenerate(t, tc.before, tc.after, tc.hook, tc.later)
		if (err != nil) != (tc.want != "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// P8, for the words of a flag: a new enum value that is an old one in another
// case takes the word that meant the old one.
func TestAnEnumWordKeepsItsMeaning(t *testing.T) {
	t.Parallel()
	const before = `type Query { doc(level: Level, many: [Level!], in: In): Int } input In { deep: Level } enum Level { LOW HIGH }`
	with := func(values string) string { return strings.Replace(before, "LOW HIGH", values, 1) }
	word := func(m *Model) error {
		m.Field("doc").Arg("level").Flag = ""
		return m.Positional(m.Field("doc"), "level")
	}
	limited := func(m *Model) error {
		for _, name := range []string{"level", "many", "in.deep"} {
			m.Field("doc").Arg(name).Choices = []string{"LOW", "HIGH"}
		}
		return nil
	}
	for name, tc := range map[string]struct {
		after       string
		hook, later func(*Model) error
		want        []string
	}{
		"the same":         {before, noHook, noHook, nil},
		"another value":    {with("LOW MID HIGH"), noHook, noHook, nil},
		"before it":        {with("LOW high HIGH"), noHook, noHook, []string{`argument level: the word high sent HIGH and would send high`, "argument many: the word high", "argument in.deep: the word high", `c.Arg("level").Choices`, "describe.json"}},
		"behind it":        {with("LOW HIGH High"), noHook, noHook, []string{"argument level: the word High sent HIGH and would send High"}},
		"a word, no flag":  {with("LOW high HIGH"), word, word, []string{"argument level: the word high sent HIGH"}},
		"settled":          {with("LOW high HIGH"), noHook, limited, nil},
		"the old one gone": {with("LOW high"), noHook, noHook, nil},
	} {
		err := regenerate(t, before, tc.after, tc.hook, tc.later)
		if (err != nil) != (tc.want != nil) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v does not say %q", name, err, want)
			}
		}
	}
}
