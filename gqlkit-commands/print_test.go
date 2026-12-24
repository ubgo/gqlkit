package commands_test

import (
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// A list a handler never filled prints as an empty list, at any depth.
func TestPrintANilList(t *testing.T) {
	t.Parallel()
	type inner struct {
		Rows []string `json:"rows"`
		Gone []string `json:"gone,omitempty"`
	}
	for want, print := range map[string]func(*commands.Ctx) error{
		"[]\n":               func(c *commands.Ctx) error { return commands.Print(c, []string(nil)) },
		`{"rows":[]}` + "\n": func(c *commands.Ctx) error { return commands.Print(c, inner{}) },
		`{"late":[]}` + "\n": func(c *commands.Ctx) error { return commands.Print(c, map[string][]int{"late": nil}) },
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
