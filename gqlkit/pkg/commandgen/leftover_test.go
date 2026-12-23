package commandgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestLeftoverFiles (blind test 7, I50): a file the generator wrote and no
// longer writes is noted at every later generation until it is gone, and
// stays; a file of the app's, one still written and a folder are not noted.
func TestLeftoverFiles(t *testing.T) {
	t.Parallel()
	const names = `{{define "names_gen.go"}}` + GeneratedHeader + "\n\npackage cmdlist\n{{end}}"
	page := func(file string) Option {
		return Hook(func(m *Model) error { m.Agents.LlmsTxt = commandspec.Ptr(file); return nil })
	}
	unnamed := Hook(func(*Model) error { return nil })
	for _, tc := range []struct {
		name          string
		before, after []Option
		want          []string
	}{
		{"nothing changed", []Option{Hook(named), Templates(names)}, []Option{Hook(named), Templates(names)}, nil},
		{"no app name", []Option{Hook(named)}, []Option{unnamed}, []string{"llms.txt"}},
		{"page off", []Option{Hook(named)}, []Option{Hook(named), page("")}, []string{"llms.txt"}},
		{"page renamed", []Option{Hook(named), page("agents.md")}, []Option{Hook(named)}, []string{"agents.md"}},
		{"template gone", []Option{Hook(named), Templates(names)}, []Option{Hook(named)}, []string{"names_gen.go"}},
		{"both", []Option{Hook(named), Templates(names)}, []Option{unnamed}, []string{"llms.txt", "names_gen.go"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			schema, out := filepath.Join(dir, "s.graphql"), filepath.Join(dir, "cmdlist")
			own := map[string]string{"own.go": "package cmdlist\n\n// quotes: " + GeneratedHeader + "\n", "notes.txt": "# acme\n\nOur notes.\n", "README.md": ""}
			if err := os.MkdirAll(filepath.Join(out, "sub_gen.go"), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, text := range own {
				if err := os.WriteFile(filepath.Join(out, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(schema, []byte(`type Query { ok: Int }`), 0o600); err != nil {
				t.Fatal(err)
			}
			generate := func(opts []Option) []string {
				sum, err := Generate(Config{Schema: []string{schema}, Output: out}, opts...)
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, n := range sum.Notes {
					if file, _, ok := strings.Cut(n, " is no longer generated"); ok {
						got = append(got, file)
					}
				}
				return got
			}
			if got := generate(tc.before); got != nil {
				t.Errorf("the first generation notes %v", got)
			}
			for range 2 {
				if got := generate(tc.after); !slices.Equal(got, tc.want) {
					t.Errorf("noted %v, want %v", got, tc.want)
				}
			}
			for _, f := range append(tc.want, "own.go", "notes.txt") {
				if _, err := os.Stat(filepath.Join(out, f)); err != nil {
					t.Errorf("not left alone: %v", err)
				}
			}
			for _, f := range tc.want {
				if err := os.Remove(filepath.Join(out, f)); err != nil {
					t.Fatal(err)
				}
			}
			if got := generate(tc.after); got != nil {
				t.Errorf("noted after it was deleted: %v", got)
			}
		})
	}
}
