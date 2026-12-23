package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestReservedNames: a word cobra or the runner owns (help, completion,
// the two words the shell asks with, describe, api) is refused in every
// way a hook can take it, and a name Naming gives falls back. A command
// named completion passed, and the app had no shell completion.
func TestReservedNames(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { thing: T things: [T!] }`
	name := func(n string) func(m *Model) error {
		return func(m *Model) error { return m.Rename("thing", n) }
	}
	ways := map[string]func(word string) func(m *Model) error{
		"command": name,
		"group":   func(w string) func(m *Model) error { return name(w + " it") },
		"alias": func(w string) func(m *Model) error {
			return func(m *Model) error {
				c := m.Field("thing")
				c.Name, c.Aliases = "it", []string{w}
				return nil
			}
		},
		"group alias": func(w string) func(m *Model) error {
			return func(m *Model) error { m.Groups = map[string][]string{"thing": {w}}; return nil }
		},
		"replaced command": func(w string) func(m *Model) error {
			return func(m *Model) error {
				c := m.Field("thing")
				c.Name, c.Custom = w, &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
				return nil
			}
		},
	}
	for _, word := range []string{"help", "completion", "__complete", "__completeNoDesc", "describe", "api"} {
		for way, hook := range ways {
			t.Run(word+"/"+way, func(t *testing.T) {
				t.Parallel()
				_, err := gen(t, sdl, Hook(named), Hook(hook(word)))
				if err == nil || !strings.Contains(err.Error(), "takes the name of the built-in "+word) {
					t.Errorf("err = %v, want the built-in's name refused", err)
				}
			})
		}
		// A generated name gives way, with a note.
		res, err := genWith(t, sdl, Config{Naming: Naming{Command: func(op *Operation) string { return word }}}, Hook(named))
		if err != nil {
			t.Fatalf("%s: a generated name: %v", word, err)
		}
		for _, c := range res.Model.Commands {
			if strings.HasPrefix(c.Name, word+" ") || c.Name == word {
				t.Errorf("a generated command is named %q", c.Name)
			}
		}
	}
	// An app may write its own completion: cobra then adds none, as the
	// app asked. Switched off, describe and api are free words.
	free := func(word string) func(m *Model) error {
		return func(m *Model) error {
			m.Agents.Describe, m.Agents.RawAPI = commandspec.Ptr(false), commandspec.Ptr(false)
			return m.Rename("thing", word)
		}
	}
	for what, hook := range map[string]func(m *Model) error{
		"own completion": func(m *Model) error {
			m.Add(&commandspec.Command{Name: "completion", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		},
		"describe is off": free("describe"), "api is off": free("api keys"), "deeper word": name("shell completion"),
	} {
		if _, err := gen(t, sdl, Hook(named), Hook(hook)); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
}
