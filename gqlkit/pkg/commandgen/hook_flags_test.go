package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestHookFlagClashFails (B5): a flag name a hook sets is never renamed:
// when it clashes with any other flag of the command (one the generator
// chose, one another hook set, a value's flag, a secret's -stdin, cobra's
// --help), generation fails naming both. Before, the hook's name was
// silently renamed back and only a summary note said so. A clash of two
// names the generator chose is still renamed, with a note.
func TestHookFlagClashFails(t *testing.T) {
	t.Parallel()
	set := func(field string, edit func(m *Model, c *commandspec.Command) error) Option {
		return Hook(on(field, edit))
	}
	for _, tc := range []struct {
		name string
		hook Option
		want []string
	}{
		{"hook name on a generated one", set("setVariable", func(_ *Model, c *commandspec.Command) error {
			c.Arg("mode").Flag = "key"
			return nil
		}), []string{"--key", "argument key", "argument mode"}},
		{"generated name after the hook's", set("setVariable", func(_ *Model, c *commandspec.Command) error {
			c.Arg("workspaceId").Flag = "value"
			return nil
		}), []string{"--value", "argument workspaceId", "argument value"}},
		{"two hook names", set("setVariable", func(_ *Model, c *commandspec.Command) error {
			c.Arg("mode").Flag, c.Arg("note").Flag = "kind", "kind"
			return nil
		}), nil},
		{"hook name on --help", set("setVariable", func(_ *Model, c *commandspec.Command) error {
			c.Arg("mode").Flag = commandspec.FlagHelp
			return nil
		}), []string{"--help", "argument mode", "cobra"}},
		{"hook name on a secret's -stdin", set("setVariable", func(_ *Model, c *commandspec.Command) error {
			c.Arg("token").Secret = true
			c.Arg("mode").Flag = "token-stdin"
			return nil
		}), []string{"--token-stdin", "argument token", "argument mode"}},
		{"hook name on a value's flag", Hook(func(m *Model) error {
			if err := m.Fill(m.Field("setVariable"), "workspaceId", "ws"); err != nil {
				return err
			}
			m.Values["ws"].Flag = commandspec.Ptr("ws")
			m.Field("setVariable").Arg("mode").Flag = "ws"
			return nil
		}), []string{"--ws", "value ws", "argument mode"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sdl := hookSDL
			if tc.want == nil {
				sdl = strings.Replace(sdl, "mode: String, token: String)", "mode: String, token: String, note: String)", 1)
				tc.want = []string{"--kind", "argument mode", "argument note"}
			}
			_, err := gen(t, sdl, Hook(named), tc.hook)
			if err == nil {
				t.Fatal("generation passed")
			}
			for _, w := range append(tc.want, "variable set") {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not name %s", err, w)
				}
			}
		})
	}
	// Two names the generator chose (user_id and userId) are renamed.
	res, err := gen(t, `type T { id: ID! } type Query { t(user_id: ID, userId: ID): T }`, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Summary.Notes, "\n"), "clashes with another flag of the command") {
		t.Errorf("no rename note: %v", res.Summary.Notes)
	}
}
