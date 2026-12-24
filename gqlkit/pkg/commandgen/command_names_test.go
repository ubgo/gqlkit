package commandgen

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAHookFindsACommandByItsPrintedName (blind test 8, J74): the summary
// named a command "api-query", m.Command("api-query") was nil, and
// m.Command("a-b") gave one of two commands without a word. After every
// hook that takes a name or gives one back, each command is found by the
// name a generation that ends there prints, and only by its own.
func TestAHookFindsACommandByItsPrintedName(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { api(id: ID!): T help: T describe: T completion: T a_b: T aB: T aBQuery: T ping: T list: [T!] user: T userGet: T createUser: T }
type Mutation { ping: T createUser: T user_get: T help: T } type T { id: ID! }`
	hooks := map[string]func(m *Model) error{
		"no hook": func(*Model) error { return nil },
		"a rename that frees a name": func(m *Model) error {
			return m.Rename("a_b", "x")
		},
		"a rename that takes one": func(m *Model) error {
			return m.Rename("list", "a-b")
		},
		"a rename to a group": func(m *Model) error {
			return m.Rename("list", "ping all")
		},
		"a rename with spaces": func(m *Model) error {
			return m.Rename("list", "  a-b   all ")
		},
		"a command taken out": func(m *Model) error { m.Remove(m.Field("a_b")); return nil },
		"a command of the app's": func(m *Model) error {
			m.Add(&commandspec.Command{Name: "user get", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		},
		"an alias": func(m *Model) error {
			m.Field("list").Aliases = []string{"a-b"}
			return m.Rename("list", "all")
		},
		"no api graphql": func(m *Model) error {
			m.Agents.RawAPI, m.Agents.Describe = commandspec.Ptr(false), commandspec.Ptr(false)
			return nil
		},
	}
	who := func(c *commandspec.Command) string { return c.Kind + " " + c.Field }
	moved := 0
	for hook, act := range hooks {
		for naming, cfg := range map[string]Config{"kebab case": {}, "noun verb": {Naming: Naming{Command: GroupVerb()}}} {
			at := hook + ", " + naming
			res, err := genWith(t, sdl, cfg, Hook(act))
			if naming == "noun verb" && (hook == "an alias" || hook == "a rename that takes one") {
				continue // a-b is a group there: refused
			}
			if err != nil {
				t.Fatalf("%s: %v", at, err)
			}
			printed := map[string]string{}
			for _, c := range res.Model.Commands {
				printed[c.Name] = who(c)
			}
			if _, err := genWith(t, sdl, cfg, Hook(act), Hook(func(m *Model) error {
				for name, want := range printed {
					c := m.Command(name)
					if c == nil || who(c) != want {
						t.Errorf("%s: m.Command(%q) is %v, the summary's is %s", at, name, c, want)
					} else if c.Name != name {
						moved++
					}
				}
				return nil
			})); err != nil {
				t.Errorf("%s: %v", at, err)
			}
			for name, want := range printed {
				if c := res.Model.Command(name); c == nil || who(c) != want {
					t.Errorf("%s: once generated, Command(%q) is %v, want %s", at, name, c, want)
				}
			}
		}
	}
	if moved < 50 {
		t.Errorf("only %d names were not the ones Config.Naming gave", moved)
	}
	// A test of a hook may make its own Model; an unknown name is nil.
	m := &Model{List: &commandspec.List{Commands: []*commandspec.Command{{Name: "a b"}}}}
	if m.Command("a  b") == nil || m.Command("b") != nil {
		t.Error("a Model of a list alone finds its commands by name")
	}
}
