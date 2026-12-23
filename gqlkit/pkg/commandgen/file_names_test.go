package commandgen

import (
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Every file the generator writes goes into Config.Output itself: a
// template named like a file, and Agents.LlmsTxt, are written when the
// name is a plain file name and fail generation, naming it, when it has a
// folder (relative, "..", absolute, either slash), a blank or only dots.
// Blind test 3 (D19): "sub/notes.txt", "../escape.txt" and absolute names
// were dropped without an error.
func TestFileNamesWithAFolderFailGeneration(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { ping: Boolean }`
	for _, tc := range []struct {
		name string
		ok   bool
	}{
		{"notes.txt", true}, {".env.example", true},
		{"sub/notes.txt", false}, {"../escape.txt", false}, {"/tmp/abs.txt", false}, {`sub\notes.txt`, false},
		{"a b.txt", false}, {"tab\tname.txt", false}, {"...", false},
	} {
		res, err := gen(t, sdl, Hook(named), Templates("{{define "+strconv.Quote(tc.name)+"}}hello{{end}}"))
		switch {
		case tc.ok && (err != nil || string(res.Files[tc.name]) != "hello"):
			t.Errorf("template %q: not written (%v)", tc.name, err)
		case !tc.ok && err == nil:
			t.Errorf("template %q: generation passed, files %v", tc.name, keys(res.Files))
		case !tc.ok && !strings.Contains(err.Error(), strconv.Quote(tc.name)):
			t.Errorf("template %q: error does not name it: %v", tc.name, err)
		}
	}
	for _, tc := range []struct {
		name string
		ok   bool
	}{{"llms.txt", true}, {"AGENTS.txt", true}, {"docs/llms.txt", false}, {"../llms.txt", false}, {"/tmp/llms.txt", false}} {
		res, err := gen(t, sdl, Hook(named), Hook(func(m *Model) error { m.Agents.LlmsTxt = commandspec.Ptr(tc.name); return nil }))
		switch {
		case tc.ok && (err != nil || len(res.Files[tc.name]) == 0):
			t.Errorf("LlmsTxt %q: not written (%v)", tc.name, err)
		case !tc.ok && (err == nil || !strings.Contains(err.Error(), tc.name)):
			t.Errorf("LlmsTxt %q: want an error naming it, got %v", tc.name, err)
		}
	}
}

// TestGenerationFailureNamesOneTemplate: with several bad file names the
// error names the same one on every run (the first in name order), so a
// golden of the failure is stable.
func TestGenerationFailureNamesOneTemplate(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { ping: Boolean }`
	tpl := Templates(`{{define "sub/notes.txt"}}s{{end}}{{define "../escape.txt"}}e{{end}}{{define "z/last.txt"}}z{{end}}`)
	for i := 0; i < 30; i++ {
		_, err := gen(t, sdl, Hook(named), tpl)
		if err == nil || !strings.Contains(err.Error(), `"../escape.txt"`) {
			t.Fatalf("run %d: want the error to name \"../escape.txt\" (first by name), got %v", i, err)
		}
	}
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
