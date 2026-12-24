package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// hardTexts are texts a format gets wrong when it does not quote: what
// each reader takes for a number, a date, a word of its own or syntax, and
// what a block, a line or a quote loses.
var hardTexts = []string{
	"", " ", "  ", "\t", "\n", "\n\n", "\r", "\r\n", "a\r\nb", "a\rb", "  x\ny", "\n  a\n b", "a\n", "a\n\n", "a\n\n\n", "a\n\nb\n", "a\n   \nb", "a\n b\n  c", "\na", "a\nb ", " a", "a ", "a\tb", "\ta", "a\n\tb",
	"? a", "?", "- a", "-", "--", "---", "...", "--- a", "-a", ": a", ":", ":a", "a:", "a: b", "a:b", "a #b", "#a", "a#b", "&a", "*a", "!a", "!!str a", "|", "|-", ">", "> a", "%a", "@a", "`a`", "[a", "a]", "[]", "{}", "{a: b}", "a, b", ",", "'", "''", "'a'", `"`, `"a"`, `a"b`, "a'b", `\`, `\\`, `a\`, `C:\data\`, `C:\data\\`, `\n`, `a\nb`, `it's \`, `it's\`, `'\`, `\'`, `\"`, `$`, `$A`, "${A}", "$(a)", "$$", "a$", "`id`",
	"true", "True", "TRUE", "false", "yes", "Yes", "no", "NO", "on", "Off", "y", "N", "null", "Null", "~", "nil", "none", ".inf", "-.inf", "+.INF", ".nan", ".NaN", "inf", "nan", "=", "<<", "<", "<a>",
	"0", "-0", "1", "+1", "-1", "01", "0o7", "007", "0x1F", "0b1", "1_000", "1.5", "1.", ".5", "1e5", "1E5", "1e+5", "1.0e+5", "-1.5e-3", "12:30:45", "1:20", "190:20:30.15", "12e03", "685_230.15",
	"2026-12-23", "2026-12-23T10:00:00Z", "2026-12-23 10:00:00", "2001-12-14t21:59:43.10-05:00", "2026-1-2", "10:00", "1 Main St", "555-0101", "3f9a", "9e9",
	"\x00", "a\x00b", "\x07", "\x1b[31m", "\x7f", "\u0080", "\u0085", "a\u0085b", "\u00a0", "a\u00a0b", "\u2028", "a\u2029b", "\ufeff", "\ufeffa", "\ufffd", "\ufffe", "\u200b", "\u00ad", "é", "naïve ünïcode", "日本語", "\U0001F600", "•", "—", "\U000e0001",
	"key: value\nother: [1, 2]\n", "#!/bin/sh\necho \"$A\"\n", "-----BEGIN KEY-----\nMIIB\n-----END KEY-----\n", "a\n---\nb", "a\n...\n", "a\n# b", "| a\nb", strings.Repeat("long ", 300), strings.Repeat("k", 2000), "a\n" + strings.Repeat("é", 700),
}

// randomTexts are n texts of the characters formats trip over.
func randomTexts(n int) []string {
	const seed = 51
	rnd := rand.New(rand.NewSource(seed))
	alphabet := []rune("ab01eExyn .:-#?|>&*!%@`'\"\\$~=,[]{}<+_/\n\n\r\t\x00\x1b\x7f\u0085\u00a0\u2028\ufeffé日\U0001F600")
	out := make([]string, n)
	for i := range out {
		r := make([]rune, rnd.Intn(9))
		for j := range r {
			r[j] = alphabet[rnd.Intn(len(alphabet))]
		}
		out[i] = string(r)
	}
	return out
}

// shapes are the places a text can stand in an answer, each a document.
func shapes(s string) []any {
	obj := func(pairs ...any) *Object {
		o := &Object{Values: map[string]any{}}
		for i := 0; i < len(pairs); i += 2 {
			o.Set(pairs[i].(string), pairs[i+1])
		}
		return o
	}
	return []any{
		s,
		obj("name", s, "after", "x"),
		obj(s, "v", "after", json.Number("1")),
		[]any{s, "x"},
		obj(s, obj(s, []any{s, obj("a", s, s, nil), []any{s, []any{s}}, obj(), []any{}}), "after", true),
		[]any{[]any{obj("a", s, "b", obj("c", s))}, obj("l", []any{s})},
	}
}

// jsonOf is v as compact JSON with sorted keys and numbers by value.
func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var plain any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&plain); err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(plain)
	return string(b)
}

// pyYAML reads the documents of each text of a JSON list as PyYAML (YAML
// 1.1) does and writes them back as JSON, or the error.
const pyYAML = `
import json, sys, yaml
out = []
for text in json.load(sys.stdin):
    try:
        docs = list(yaml.load_all(text, Loader=yaml.SafeLoader))
        out.append(json.dumps(docs, sort_keys=True, default=lambda x: "NOT JSON: " + repr(x)))
    except Exception as e:
        out.append("ERROR: " + str(e))
json.dump(out, sys.stdout)
`

// readPyYAML is every text read by PyYAML; the test is skipped without it.
func readPyYAML(t *testing.T, texts []string) []string {
	t.Helper()
	if err := exec.Command("python3", "-I", "-c", "import yaml").Run(); err != nil {
		t.Skip("python3 with PyYAML is not available:", err)
	}
	in, _ := json.Marshal(texts)
	cmd := exec.Command("python3", "-I", "-c", pyYAML)
	cmd.Stdin = bytes.NewReader(in)
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("python3: %v", err)
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// readGoccy is a text read by goccy/go-yaml (YAML 1.2).
func readGoccy(text string) (docs []any, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	d := yaml.NewDecoder(strings.NewReader(text))
	for {
		var v any
		if err := d.Decode(&v); err != nil {
			if err.Error() == "EOF" {
				return docs, nil
			}
			return docs, err
		}
		docs = append(docs, v)
	}
}

// -o yaml wrote some texts as another value or as no YAML at
// all, and several values as one. Every hard text and random ones, in
// every place and depth, one value and several, reads back as it was with
// a parser of YAML 1.1 (PyYAML) and one of 1.2 (goccy).
func TestYAMLReadsBack(t *testing.T) {
	t.Parallel()
	var texts, want []string
	add := func(values ...any) {
		var b bytes.Buffer
		for i, v := range values {
			if err := (Format{Kind: commandspec.FormatYAML}).Write(&b, v, Options{Context: t.Context(), Next: i > 0}); err != nil {
				t.Fatal(err)
			}
		}
		texts, want = append(texts, b.String()), append(want, jsonOf(t, values))
	}
	all := append(append([]string{}, hardTexts...), randomTexts(3000)...)
	for i, s := range all {
		sh := shapes(s)
		for _, v := range sh {
			add(v)
		}
		add(sh[1], sh[0], sh[3], all[(i+1)%len(all)])
		// The key-value format's yaml style, the text as key and value.
		var b bytes.Buffer
		row := []any{map[string]any{"k": s, "v": s}}
		if err := (Format{Kind: commandspec.FormatKeyValue, Style: commandspec.KVYAML, Key: ".k", Value: ".v"}).Write(&b, row, Options{Context: t.Context()}); err != nil {
			t.Fatal(err)
		}
		texts, want = append(texts, b.String()), append(want, jsonOf(t, []any{map[string]any{s: s}}))
	}
	check := func(parser string, i int, got string) {
		t.Helper()
		if got != want[i] {
			t.Errorf("%s reads\n%q\nas %s\nwant %s", parser, texts[i], got, want[i])
		}
	}
	for i, text := range texts {
		if !utf8.ValidString(text) {
			t.Fatalf("not UTF-8: %q", text)
		}
		docs, err := readGoccy(text)
		got := fmt.Sprint(err)
		if err == nil {
			got = jsonOf(t, docs)
		}
		if check("goccy", i, got); t.Failed() {
			return
		}
	}
	for i, got := range readPyYAML(t, texts) {
		if !strings.HasPrefix(got, "ERROR") {
			var v any
			d := json.NewDecoder(strings.NewReader(got))
			d.UseNumber()
			_ = d.Decode(&v)
			got = jsonOf(t, v)
		}
		if check("PyYAML", i, got); t.Failed() {
			return
		}
	}
}

// The numbers of JSON are numbers for both, 1e21 too, and the same ones.
func TestYAMLNumbersReadBack(t *testing.T) {
	t.Parallel()
	numbers := []string{"0", "-0", "7", "-7", "1.5", "0.1", "1e21", "1E5", "1e+5", "1e-7", "-2.5E-7", "1.0e+5", "12.50", "98765432109876543210", "1.2345678901234567890123"}
	texts := make([]string, len(numbers))
	for i, n := range numbers {
		var b bytes.Buffer
		if err := (Format{Kind: commandspec.FormatYAML}).Write(&b, []any{json.Number(n), "x"}, Options{Context: t.Context()}); err != nil {
			t.Fatal(err)
		}
		texts[i] = b.String()
		if written := strings.TrimPrefix(strings.SplitN(texts[i], "\n", 2)[0], "- "); !sameNumber(written, n) {
			t.Errorf("%s is written %s", n, written)
		}
	}
	for i, got := range readPyYAML(t, texts) {
		var v [][]any
		d := json.NewDecoder(strings.NewReader(got))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			t.Fatalf("%s: %s", numbers[i], got)
		}
		n, ok := v[0][0].(json.Number)
		want, _ := new(big.Float).SetString(numbers[i])
		wantF, _ := want.Float64()
		f, _ := n.Float64()
		if !ok || f != wantF {
			t.Errorf("PyYAML reads %q as %v, want the number %s", texts[i], v[0][0], numbers[i])
		}
	}
}

// sameNumber reports whether two number texts are the same number.
func sameNumber(a, b string) bool {
	x, y := rational(digits{json.Number(a)}), rational(digits{json.Number(b)})
	return x != nil && y != nil && x.Cmp(y) == 0
}
