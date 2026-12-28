package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
)

func TestTextFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	page := write("page.md", "# Home\n\nWelcome, alice.\n")
	empty := write("empty.md", "")
	latin1 := write("latin1.md", "caf\xe9")
	for _, c := range []struct {
		name  string
		value string
		stdin string
		code  int
		sent  any // the variable markdown; nil: nothing was sent
		err   string
	}{
		{"the text", "# Home", "", 0, "# Home", ""},
		{"an empty text", "", "", 0, "", ""},
		{"a file, byte for byte", "@" + page, "", 0, "# Home\n\nWelcome, alice.\n", ""},
		{"an empty file", "@" + empty, "", 0, "", ""},
		{"stdin as -", "-", "from\r\nstdin\n", 0, "from\r\nstdin\n", ""},
		{"stdin as @-", "@-", "piped", 0, "piped", ""},
		{"stdin as @/dev/stdin", "@/dev/stdin", "piped", 0, "piped", ""},
		{"@@ is one @", "@@alice", "", 0, "@alice", ""},
		{"@@ alone", "@@", "", 0, "@", ""},
		{"an @ inside", "mail alice@example.com", "", 0, "mail alice@example.com", ""},
		{"a - inside", "- item", "", 0, "- item", ""},
		{"no file", "@" + filepath.Join(dir, "missing.md"), "", 2, nil, "no such file"},
		{"a folder", "@" + dir, "", 2, nil, "is a directory"},
		{"@ alone", "@", "", 2, nil, "names no file"},
		{"empty stdin", "-", "", 2, nil, "stdin is empty"},
		{"a file that is not UTF-8", "@" + latin1, "", 2, nil, "not UTF-8"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := fake.New(t, map[string]func(map[string]any) string{"updatePage": fake.Data(`{"updatePage":{"id":"p1","title":"Home"}}`)})
			r := s.Run(run, false, c.stdin, "pages", "update", "--id", "p1", "--markdown", c.value)
			var sent any
			if len(s.Requests) > 0 {
				sent = s.Requests[0].Variables["markdown"]
			}
			if r.Code != c.code || sent != c.sent || !strings.Contains(r.Err, c.err) || c.code != 0 && r.Out != "" {
				t.Errorf("exit %d, sent %q, %d requests\nstdout %q\nstderr %q", r.Code, sent, len(s.Requests), r.Out, r.Err)
			}
		})
	}
}

// TestTwoFromStdin: stdin holds one value a run; the second flag that reads it
// finds it empty, and nothing is sent.
func TestTwoFromStdin(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"createPage": fake.Data(`{"createPage":{"id":"p1","title":"Home"}}`)})
	if r := s.Run(run, false, "text", "pages", "create", "--title", "-", "--markdown", "-"); r.Code != 2 || len(s.Requests) != 0 || !strings.Contains(r.Err, "stdin is empty") {
		t.Errorf("exit %d, %d sent: %s", r.Code, len(s.Requests), r.Err)
	}
	r := s.Run(run, false, "# Home\n", "pages", "create", "--title", "@@home", "--markdown", "-")
	if r.Code != 0 || s.Requests[0].Variables["title"] != "@home" || s.Requests[0].Variables["markdown"] != "# Home\n" {
		t.Errorf("exit %d %s: %v", r.Code, r.Err, s.Requests)
	}
}

// TestOnlyAnnotated: a flag without the annotation takes its text as it is.
func TestOnlyAnnotated(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"updatePage": fake.Data(`{"updatePage":{"id":"p1","title":"Home"}}`)})
	if r := s.Run(run, false, "ignored", "pages", "update", "--id", "p1", "--title", "-", "--markdown", "@@x"); r.Code != 0 || s.Requests[0].Variables["title"] != "-" || s.Requests[0].Variables["markdown"] != "@x" {
		t.Errorf("exit %d %s: %v", r.Code, r.Err, s.Requests)
	}
	if r := s.Run(run, false, "", "pages", "update", "--id", "p1", "--version", "2"); r.Code != 0 || len(s.Requests[1].Variables) != 2 {
		t.Errorf("left out, nothing is read: exit %d %v", r.Code, s.Requests[1].Variables)
	}
}

// TestHelp: the help says what the flag takes.
func TestHelp(t *testing.T) {
	r := fake.New(t, nil).Run(run, false, "", "pages", "create", "--help")
	if strings.Count(r.Out, "(text, @file, or - for stdin)") != 2 || !strings.Contains(r.Out, "in Markdown (required) (text, @file") {
		t.Error(r.Out)
	}
}
