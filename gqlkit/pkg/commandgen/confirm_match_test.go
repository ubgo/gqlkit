package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const matchGenSDL = `
input Pin { code: String! }
type Query { ok: Boolean }
type Mutation {
  dropWidget(id: ID!, name: String, ids: [ID!], force: Boolean, pin: String): Boolean
}`

// TestConfirmMatchChecked (G53): generation refuses a Confirm.Match that
// names no argument, a secret one, a list or a kind nobody types back, and
// writes a good one into the list.
func TestConfirmMatchChecked(t *testing.T) {
	t.Parallel()
	for match, want := range map[string]string{
		"nope":  `Confirm.Match: no argument nope; the command has id, name`,
		"pin":   "argument pin is secret",
		"ids":   "argument ids is a list",
		"force": "argument force is bool",
		"name":  "argument name is read from a file",
	} {
		_, err := genWith(t, matchGenSDL, Config{}, Hook(func(m *Model) error {
			c := m.Field("dropWidget")
			c.Arg("pin").Secret = true
			c.Arg("name").File = match == "name"
			c.Confirm = &commandspec.Confirm{Match: match}
			return nil
		}))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Match %q: err %v, want %q", match, err, want)
		}
	}
	res, err := genWith(t, matchGenSDL, Config{}, Hook(func(m *Model) error {
		m.Field("dropWidget").Confirm = &commandspec.Confirm{Match: "name"}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Files["commands_gen.go"]), `Match: "name"`) {
		t.Errorf("the generated code lacks Match")
	}
}
