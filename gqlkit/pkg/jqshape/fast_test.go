package jqshape

import (
	"strings"
	"testing"
	"time"
)

// TestReadsIsFast: the check runs before every request with a --jq, so what
// it asks jq is bounded, whatever the expression. A long or a deep one is
// read in part, and never refused for that.
func TestReadsIsFast(t *testing.T) {
	deep := func(open, in, shut string, n int) string {
		return strings.Repeat(open, n) + in + strings.Repeat(shut, n)
	}
	for name, text := range map[string]string{
		"nested calls":        ".title | " + deep("ltrimstr(", `"x"`, ")", 300),
		"nested sub":          ".title | " + deep(`sub("a"; `, `"b"`, ")", 100),
		"nested lists":        deep("[", ".id", "]", 500),
		"nested ifs":          deep("if .id then ", ".id", " else .title end", 200),
		"a long pipe":         "." + strings.Repeat(` | tostring | ltrimstr("x") | test("y")`, 500),
		"a long list":         "[" + strings.Repeat(`(.id | gsub("a"; "b")), `, 1000) + "1]",
		"alternatives":        deep("(.id // ", ".title", ")", 200),
		"functions of itself": "def f: if .id then f else (f, f) end; f",
		"a big number":        `[jn(1e18; 1), ("a" * 1e9), (null | setpath([100000000]; 1))] | length`,
		"it never ends":       `[repeat(1)], [range(1; 0; 0)], (def f: f; f)`,
	} {
		start := time.Now()
		_, why, _ := Reads(text, objectOf(map[string]func(string) *Value{"id": id, "title": one(Text)})("a row"))
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: read in %s", name, took)
		}
		if why != nil {
			t.Errorf("%s: refused (%s)", name, why.Plain)
		}
	}
}
