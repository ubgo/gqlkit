package output

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const sample = `{"values":[{"key":"API_URL","value":"https://api.example.com"},{"key":"DB","value":"a \"b\"\nc"}],"project":"shop"}`

func decode(t *testing.T, s string) any {
	t.Helper()
	v, err := Decode([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestJSONKeepsOrder(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := Write(&b, decode(t, `{"z":1,"a":{"y":2,"b":3},"n":12345678901234567}`), Options{}); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != `{"z":1,"a":{"y":2,"b":3},"n":12345678901234567}`+"\n" {
		t.Fatalf("got %s", got)
	}
}

func TestYAMLKeepsOrder(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := Write(&b, decode(t, `{"z":1,"a":"x"}`), Options{Format: commandspec.Format{Kind: commandspec.FormatYAML}}); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "z: 1\na: x\n" {
		t.Fatalf("got %q", got)
	}
}

func TestKeyValueStyles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		style, want string
		wantErr     bool
	}{
		{commandspec.KVDotenv, "API_URL=https://api.example.com\nDB='a \"b\"\nc'\n", false},
		{commandspec.KVShell, "export API_URL='https://api.example.com'\nexport DB='a \"b\"\nc'\n", false},
		{commandspec.KVYAML, "API_URL: \"https://api.example.com\"\nDB: \"a \\\"b\\\"\\nc\"\n", false},
		{commandspec.KVJSON, `{"API_URL":"https://api.example.com","DB":"a \"b\"\nc"}` + "\n", false},
		{commandspec.KVPlain, "", true},
	} {
		var b bytes.Buffer
		err := Write(&b, decode(t, sample), Options{Format: commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".values", Key: "key", Value: "value", Style: tc.style}})
		if (err != nil) != tc.wantErr {
			t.Fatalf("%s: err = %v", tc.style, err)
		}
		if !tc.wantErr && b.String() != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.style, b.String(), tc.want)
		}
	}
}

func TestTable(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	data := decode(t, `[{"id":"n_01","title":"Groceries","done":false,"createdAt":"2026-12-19T09:00:00Z","user":{"name":"alice"}}]`)
	var b bytes.Buffer
	err := Write(&b, data, Options{Format: commandspec.Format{Kind: commandspec.FormatTable}, TimeMode: commandspec.TimeRelative, Now: func() time.Time { return now },
		Columns: []commandspec.Column{commandspec.ColumnFromPath("title"), commandspec.ColumnFromPath("createdAt"), {Title: "USER", Path: ".user.name"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "TITLE      CREATED  USER\nGroceries  3h ago   alice\n"
	if b.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", b.String(), want)
	}
	b.Reset()
	if err := Write(&b, data, Options{Format: commandspec.Format{Kind: commandspec.FormatTable}, NoHeaders: true, MaxColumns: 2}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(b.String()) != "n_01  Groceries" {
		t.Fatalf("scalar columns: %q", b.String())
	}
}

func TestMask(t *testing.T) {
	t.Parallel()
	data := decode(t, `{"values":[{"key":"A","value":"s1"},{"key":"B","value":null}],"secret":"top"}`)
	Mask(data, []string{".values[].value", ".secret"}, "***")
	var b bytes.Buffer
	_ = WriteJSONLine(&b, data)
	if got := b.String(); got != `{"values":[{"key":"A","value":"***"},{"key":"B","value":null}],"secret":"***"}`+"\n" {
		t.Fatalf("got %s", got)
	}
	list := decode(t, `[{"id":1,"secret":"x"}]`)
	Mask(list, []string{".[].secret"}, "***")
	b.Reset()
	_ = WriteJSONLine(&b, list)
	if !strings.Contains(b.String(), `"secret":"***"`) {
		t.Fatalf("list mask: %s", b.String())
	}
	keyed := decode(t, `{"a":{"secret":"x"}}`)
	MaskKeysWhen(keyed, map[string]bool{"secret": true}, nil, "***")
	b.Reset()
	_ = WriteJSONLine(&b, keyed)
	if !strings.Contains(b.String(), `"***"`) {
		t.Fatalf("key mask: %s", b.String())
	}
}

// TestMaskWholeAnswer: the path "." is an answer that is itself secret.
func TestMaskWholeAnswer(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]any{`"tok_1"`: "***", `null`: nil} {
		if got := Mask(decode(t, in), []string{"."}, "***"); got != want {
			t.Errorf("%s masked as %v, want %v", in, got, want)
		}
	}
}

func TestLinesAndTemplate(t *testing.T) {
	t.Parallel()
	data := decode(t, `[{"customer":{"email":"alice@example.com"}},{"customer":{"email":"bob@example.com"}}]`)
	var b bytes.Buffer
	if err := Write(&b, data, Options{Format: commandspec.Format{Kind: commandspec.FormatLines, Path: ".customer.email"}}); err != nil {
		t.Fatal(err)
	}
	if b.String() != "alice@example.com\nbob@example.com\n" {
		t.Fatalf("lines: %q", b.String())
	}
	b.Reset()
	if err := Write(&b, data, Options{Format: commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{len .}} customers\n"}}); err != nil {
		t.Fatal(err)
	}
	if b.String() != "2 customers\n" {
		t.Fatalf("template: %q", b.String())
	}
}

func TestRelative(t *testing.T) {
	t.Parallel()
	for d, want := range map[time.Duration]string{30 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 72 * time.Hour: "3d ago", -2 * time.Hour: "in 2h"} {
		if got := Relative(d); got != want {
			t.Errorf("Relative(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestQuoteDotenv(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "''"},
		{"plain_value-1.2:3/4@5+6=7%8^9~0,", "plain_value-1.2:3/4@5+6=7%8^9~0,"},
		{"has space", "'has space'"},
		{"cost $5 and ${HOME}", "'cost $5 and ${HOME}'"},
		{"two\nlines", "'two\nlines'"},
		{`it's $HOME "x" \ y`, `"it's \$HOME \"x\" \\ y"`},
		{"it's\r\nnext", `"it's\r\nnext"`},
	} {
		if got := QuoteDotenv(tc.in); got != tc.want {
			t.Errorf("QuoteDotenv(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

// TestTableOfKeyedObjects: one object of objects (counts per user) prints
// one row per key instead of empty lines.
func TestTableOfKeyedObjects(t *testing.T) {
	t.Parallel()
	data := decode(t, `{"alice":{"open":2,"done":1},"bob":{"open":0,"done":3}}`)
	var b bytes.Buffer
	if err := Write(&b, data, Options{Format: commandspec.Format{Kind: commandspec.FormatTable}}); err != nil {
		t.Fatal(err)
	}
	want := "KEY    OPEN  DONE\nalice  2     1\nbob    0     3\n"
	if b.String() != want {
		t.Fatalf("got\n%q\nwant\n%q", b.String(), want)
	}
}

// TestTableOfMixedTypes (regression: a union list tabled only the first
// row's fields, so a User row after a Todo row showed empty cells): the
// columns are every row's scalar fields in the order they first appear.
func TestTableOfMixedTypes(t *testing.T) {
	t.Parallel()
	data := decode(t, `[{"__typename":"Todo","id":"1","text":"Buy milk"},{"__typename":"User","id":"2","name":"Ann","tags":["x"]}]`)
	var b bytes.Buffer
	if err := Write(&b, data, Options{Format: commandspec.Format{Kind: commandspec.FormatTable}}); err != nil {
		t.Fatal(err)
	}
	want := "TYPENAME  ID  TEXT      NAME\nTodo      1   Buy milk\nUser      2             Ann\n"
	if b.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// TestMaskWhen: a conditional secret field is masked where its condition
// field is true or missing, and left where it is false; MaskKeysWhen (the
// --select fallback) does the same by field name.
func TestMaskWhen(t *testing.T) {
	t.Parallel()
	const in = `{"values":[{"key":"A","value":"plain","secret":false},{"key":"B","value":"hidden","secret":true},{"key":"C","value":"unknown"}]}`
	want := `{"values":[{"key":"A","value":"plain","secret":false},{"key":"B","value":"***","secret":true},{"key":"C","value":"***"}]}` + "\n"
	data := decode(t, in)
	MaskWhen(data, []string{".values[].value"}, map[string]string{".values[].value": "secret"}, "***")
	var b bytes.Buffer
	_ = WriteJSONLine(&b, data)
	if b.String() != want {
		t.Errorf("MaskWhen:\n got %s\nwant %s", b.String(), want)
	}
	keyed := decode(t, in)
	MaskKeysWhen(keyed, map[string]bool{"value": true}, map[string]string{"value": "secret"}, "***")
	b.Reset()
	_ = WriteJSONLine(&b, keyed)
	if b.String() != want {
		t.Errorf("MaskKeysWhen:\n got %s\nwant %s", b.String(), want)
	}
}
