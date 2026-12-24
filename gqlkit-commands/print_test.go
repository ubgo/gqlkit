package commands_test

import (
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// What a handler never filled: a list prints as an empty list, at any depth, and
// a secret the server does not have as nothing.
func TestPrintWhatIsNil(t *testing.T) {
	t.Parallel()
	type inner struct {
		Rows []string `json:"rows"`
		Gone []string `json:"gone,omitempty"`
	}
	// As the generator writes an answer: a secret the server left null.
	type account struct {
		ID  string           `json:"id"`
		Key *commands.Secret `json:"key,omitzero"`
	}
	for want, print := range map[string]func(*commands.Ctx) error{
		"[]\n":               func(c *commands.Ctx) error { return commands.Print(c, []string(nil)) },
		`{"rows":[]}` + "\n": func(c *commands.Ctx) error { return commands.Print(c, inner{}) },
		`{"late":[]}` + "\n": func(c *commands.Ctx) error { return commands.Print(c, map[string][]int{"late": nil}) },
		`{"id":"a"}` + "\n":  func(c *commands.Ctx) error { return commands.Print(c, account{ID: "a"}) },
		"null\n":             func(c *commands.Ctx) error { return commands.Print(c, (*inner)(nil)) },
	} {
		s := &session{t: t, code: func(code *cmdlist.Code) {
			code.StatusCommand = func(c *commands.Ctx, _ cmdlist.StatusInput) error { return print(c) }
		}}
		if code := s.run("status"); code != 0 || s.stdout.String() != want {
			t.Errorf("exit %d, printed %q, want %q: %s", code, s.stdout.String(), want, s.stderr.String())
		}
	}
}

// --jq over a command whose own format is called json prints plain JSON.
func TestJQOverTheCommandsOwnJSON(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{"--jq .[0].key": "\"URL\"\n", "--jq length": "2\n"} {
		s := &session{t: t}
		if code := s.run(append([]string{"variable", "export"}, strings.Fields(args)...)...); code != 0 || s.stdout.String() != want {
			t.Errorf("%s: exit %d, printed %q: %s", args, code, s.stdout.String(), s.stderr.String())
		}
	}
}
