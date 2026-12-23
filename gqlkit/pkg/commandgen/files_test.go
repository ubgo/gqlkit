package commandgen

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 6 (H21, H26, H29): what the generator writes and from what.
// LlmsTxt = "commands_gen.go" put the page over the code and exited 0, a
// keyword as Package printed the whole generated file, and a misspelt or
// empty template block was dropped without a word. Each is refused in a
// few lines naming the setting; the ones that work still do.
func TestGeneratedFilesAreTheOnesNamed(t *testing.T) {
	t.Parallel()
	llms := func(name string) Option {
		return Hook(func(m *Model) error { m.Agents.LlmsTxt = commandspec.Ptr(name); return nil })
	}
	inHook := func(pkg string) Option {
		return Hook(func(m *Model) error { m.Package = pkg; return nil })
	}
	const blocks = `it is no file name, no template calls it and the built-in blocks are arg, command, header, list, settings`
	cases := []struct {
		name string
		opts []Option
		want string
	}{
		{"the page over the code", []Option{llms("commands_gen.go")}, `Agents.LlmsTxt "commands_gen.go": commands_gen.go is written there too`},
		{"the page over the code, other case", []Option{llms("Commands_Gen.go")}, `Agents.LlmsTxt "Commands_Gen.go": commands_gen.go is written there too`},
		{"the page over a template's file", []Option{Templates(`{{define "notes.txt"}}n{{end}}`), llms("Notes.txt")}, `Agents.LlmsTxt "Notes.txt": notes.txt is written there too`},
		{"the page as Go", []Option{llms("page.go")}, `Agents.LlmsTxt "page.go": the page is Markdown, not Go`},
		{"the page elsewhere", []Option{Templates(`{{define "notes.txt"}}n{{end}}`), llms("agents.md")}, ""},

		{"a misspelt block", []Option{Templates(`{{define "heder"}}x{{end}}`)}, `Templates text 1: block "heder" does nothing: ` + blocks},
		{"a misspelt block in the second text", []Option{Templates(`{{define "notes.txt"}}n{{end}}`, `{{define "Header"}}x{{end}}`)}, `Templates text 2: block "Header" does nothing: ` + blocks},
		{"a block that calls itself", []Option{Templates(`{{define "again"}}{{if .App}}{{template "again" .}}{{end}}{{end}}`)}, `block "again" does nothing`},
		{"a .tmpl name", []Option{Templates(`{{define "notes.tmpl"}}x{{end}}`)}, `block "notes.tmpl" does nothing`},
		{"an empty built-in block", []Option{Templates(`{{define "header"}} {{/* none */}} {{end}}`)}, `Templates text 1: block "header" is empty, which replaces nothing; write {{""}} in it for no text`},
		{"text outside a block", []Option{Templates(`hello {{define "notes.txt"}}n{{end}}`)}, `Templates text 1: the text outside a {{define}} goes to no file`},
		{"a called helper", []Option{Templates(
			`{{/* files */}}{{define "notes.txt"}}{{range .Commands}}{{with .Name}}{{template "one" .}}{{else}}{{template "none"}}{{end}}{{end}}{{end}}`,
			"{{define \"one\"}}{{.}}{{end}}\n{{define \"none\"}}{{end}}\n")}, ""},
		{"a header", []Option{Templates(`{{define "header"}}` + GeneratedHeader + "\npackage {{.Package}}\nimport \"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec\"\n{{end}}")}, ""},
	}
	bad := []string{"cmd-list", "a.b", "a b", "2go", "_", "é!"}
	for k := token.BREAK; k <= token.VAR; k++ {
		bad = append(bad, k.String())
	}
	schema := filepath.Join(t.TempDir(), "s.graphql")
	if err := os.WriteFile(schema, []byte(hookSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range bad {
		if p == "" || strings.HasPrefix(p, "token(") {
			continue
		}
		cases = append(cases, struct {
			name string
			opts []Option
			want string
		}{"a hook's package " + p, []Option{inHook(p)}, fmt.Sprintf("Package %q is not a Go package name", p)})
		for _, cfg := range []Config{{Package: p, Output: "out"}, {Output: filepath.Join("out", p)}} {
			cfg.Schema = []string{schema}
			if _, err := Build(cfg); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("Config.Package %q is not a Go package name; set it", p)) || strings.Contains(err.Error(), "\n") {
				t.Errorf("package %+v: %.200v", cfg, err)
			}
		}
	}
	for _, tc := range cases {
		_, err := gen(t, hookSDL, append([]Option{Hook(named)}, tc.opts...)...)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: refused: %v", tc.name, err)
		case tc.want != "" && err == nil:
			t.Errorf("%s: passes generation, want %q", tc.name, tc.want)
		case tc.want != "" && !strings.Contains(err.Error(), tc.want):
			t.Errorf("%s: error %.300q does not say %q", tc.name, err, tc.want)
		}
	}
}

// Generated Go that does not parse is shown around the line the error
// names, not whole (H26): the reader's template is what to mend.
func TestGoThatDoesNotParseShowsItsLines(t *testing.T) {
	t.Parallel()
	text := `{{define "extra_gen.go"}}` + GeneratedHeader + "\npackage x\n" + strings.Repeat("// fine\n", 40) + "func {\n" + strings.Repeat("// after\n", 40) + "{{end}}"
	_, err := gen(t, hookSDL, Hook(named), Templates(text))
	if err == nil || !strings.Contains(err.Error(), "template extra_gen.go wrote Go that does not parse") || !strings.Contains(err.Error(), "  43  func {") {
		t.Fatalf("error does not show the line: %v", err)
	}
	if n := strings.Count(err.Error(), "\n"); n > 7 {
		t.Errorf("the error shows %d lines:\n%v", n, err)
	}
}
