package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// tagCount is a computed column: a row's tags, counted and joined.
func tagCount(row map[string]any) string {
	var out []string
	tags, _ := row["tags"].([]any)
	for _, x := range tags {
		s, _ := x.(string)
		out = append(out, s)
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, "+")
}

// TestColumnFuncComputesTheCell: a column with a Go function prints what
// the function computes from each row, next to plain path columns.
func TestColumnFuncComputesTheCell(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.edit = func(l *commandspec.List) {
		c := l.Command("product list")
		if c == nil {
			t.Fatal("no product list")
		}
		c.Output = &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromPath("title"), commandspec.ColumnFromFunc("TAGS", tagCount)}}
	}
	e.fake.on("products", `[{"id":"p1","title":"Mug","priceCents":900,"tags":["kitchen","gift"]},{"id":"p2","title":"Pen","priceCents":100,"tags":[]}]`)
	r := e.run("", "product", "list", "-o", "table")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	want := "TITLE  TAGS\nMug    kitchen+gift\nPen    -\n"
	if r.stdout != want {
		t.Fatalf("got\n%s\nwant\n%s", r.stdout, want)
	}
}

// replaceAndApply is a confirm condition: ask only for a real replace.
func replaceAndApply(vars map[string]any) bool {
	return vars["mode"] == "replace" && vars["apply"] == true
}

// TestConfirmIfDecides: a confirm's Go condition decides whether to ask,
// in place of the jq When.
func TestConfirmIfDecides(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.edit = func(l *commandspec.List) {
		c := l.Command("import")
		c.Confirm = &commandspec.Confirm{Message: "Replace every key?", If: replaceAndApply}
	}
	e.fake.on("importEnv", `3`)
	envFile := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envFile, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := e.run("", "import", envFile); r.code != 0 {
		t.Fatalf("merge asks nothing: exit %d %s", r.code, r.stderr)
	}
	if r := e.run("", "import", envFile, "--replace"); r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("replace without --yes: exit %d", r.code)
	}
	if r := e.run("", "import", envFile, "--replace", "--preview"); r.code != 0 {
		t.Fatalf("replace preview asks nothing: exit %d %s", r.code, r.stderr)
	}
}
