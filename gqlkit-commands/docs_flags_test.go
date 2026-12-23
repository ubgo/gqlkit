package commands

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagConstNames maps each translation flag key to the name of its
// commandspec constant (confirm -> FlagConfirm), read from the package's
// source: the keys come from commandspec.GlobalFlagValues, not a list
// kept here.
func flagConstNames(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "gqlkit", "pkg", "commandspec", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("commandspec sources: %v", err)
	}
	names := map[string]string{}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, id := range spec.Names {
				if i >= len(spec.Values) || !strings.HasPrefix(id.Name, "Flag") {
					continue
				}
				if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if v, err := strconv.Unquote(lit.Value); err == nil && slices.Contains(commandspec.GlobalFlagValues, v) {
						names[v] = id.Name
					}
				}
			}
			return true
		})
	}
	for _, key := range commandspec.GlobalFlagValues {
		if names[key] == "" {
			t.Fatalf("no commandspec constant holds %q", key)
		}
	}
	return names
}

// docSection is the text of a markdown file from the line that starts
// with start to the next heading.
func docSection(t *testing.T, file, start string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "docs", "commands", file))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, start)
	if i < 0 {
		t.Fatalf("%s: no %q", file, start)
	}
	s = s[i:]
	if j := strings.Index(s[1:], "\n#"); j >= 0 {
		s = s[:j+1]
	}
	return s
}

// The two reference lists of translation flags name every one: runner.md's
// Mount options `Flags` row by constant, generator.md's Translation flags
// by flag. Blind test 2 (C12) found FlagConfirm missing from both.
func TestDocsListEveryTranslationFlag(t *testing.T) {
	t.Parallel()
	consts := flagConstNames(t)
	row := ""
	for _, line := range strings.Split(docSection(t, "runner.md", "## Mount options"), "\n") {
		if strings.HasPrefix(line, "| `Flags` |") {
			row = line
		}
	}
	if row == "" {
		t.Fatal("runner.md: no `Flags` row under Mount options")
	}
	gen := docSection(t, "generator.md", "## Translation flags")
	for _, key := range commandspec.GlobalFlagValues {
		if !strings.Contains(row, "`"+consts[key]+"`") && !strings.Contains(row, "`commandspec."+consts[key]+"`") {
			t.Errorf("runner.md Mount options `Flags` row does not name %s", consts[key])
		}
		name, short, _ := commandspec.FlagFor(nil, key)
		if !strings.Contains(gen, "`--"+name+"`") && (short == "" || !strings.Contains(gen, "`-"+short+"`")) {
			t.Errorf("generator.md Translation flags does not name --%s", name)
		}
	}
}
