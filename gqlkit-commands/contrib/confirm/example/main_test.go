package main

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/fake"
)

func TestConfirm(t *testing.T) {
	ok := map[string]func(map[string]any) string{
		"deleteProject": fake.Data(`{"deleteProject":true}`), "moveProject": fake.Data(`{"moveProject":true}`),
	}
	for _, c := range []struct {
		name, stdin string
		terminal    bool
		args        []string
		code, sent  int
		stderr      string
	}{
		{"yes", "y\n", true, []string{"projects", "delete", "--id", "p1"}, 0, 1, "Delete project p1? [y/N] "},
		{"no", "\n", true, []string{"projects", "delete", "--id", "p1"}, 1, 0, "Delete project p1? [y/N] {\"code\":\"declined\",\"message\":\"not confirmed: nothing was sent\",\"exit\":1}\n"},
		{"end of input", "", true, []string{"projects", "delete", "--id", "p1"}, 1, 0, "Delete project p1? [y/N] \n{\"code\":\"declined\",\"message\":\"not confirmed: nothing was sent\",\"exit\":1}\n"},
		{"-y", "", false, []string{"projects", "delete", "--id", "p1", "-y"}, 0, 1, ""},
		{"no terminal", "y\n", false, []string{"projects", "delete", "--id", "p1"}, 2, 0, "{\"code\":\"confirmation_required\",\"message\":\"acme projects delete asks before it runs, and there is no terminal to ask on: pass -y\",\"exit\":2}\n"},
		{"dry run", "", false, []string{"projects", "delete", "--id", "p1", "--dry-run"}, 0, 0, ""},
		{"a value that moves the cursor", "n\n", true, []string{"projects", "delete", "--id", "p1\r\x1b[2K"}, 1, 0, "Delete project \"p1\\r\\x1b[2K\"? [y/N] {\"code\":\"declined\",\"message\":\"not confirmed: nothing was sent\",\"exit\":1}\n"},
		{"condition false", "", false, []string{"projects", "move", "--id", "p1"}, 0, 1, ""},
		{"condition true", "y\n", true, []string{"projects", "move", "--id", "p1", "--drop"}, 0, 1, "Move p1 to (not given) and drop the copy? [y/N] "},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := fake.New(t, ok)
			r := s.Run(run, c.terminal, c.stdin, c.args...)
			if r.Code != c.code || len(s.Requests) != c.sent || r.Err != c.stderr {
				t.Errorf("exit %d, %d sent, stderr %q", r.Code, len(s.Requests), r.Err)
			}
		})
	}
}
