package output

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

var now = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func write(t *testing.T, f Format, answer string, o Options) (string, error) {
	t.Helper()
	v, err := Decode([]byte(answer))
	if err != nil {
		t.Fatal(err)
	}
	o.Context, o.Now = t.Context(), now
	var b strings.Builder
	err = f.Write(&b, v, o)
	return b.String(), err
}

func table(cols ...Column) Format { return Format{Kind: commandspec.FormatTable, Columns: cols} }

func TestFormats(t *testing.T) {
	t.Parallel()
	id, owner := Column{Title: "ID", Path: ".id"}, Column{Title: "OWNER", Path: ".owner.name"}
	tmpl := func(text string) Format { return Format{Name: "t", Kind: commandspec.FormatTemplate, Template: text} }
	kv := func(style string) Format {
		return Format{Kind: commandspec.FormatKeyValue, Style: style, Key: "k", Value: "v"}
	}
	js := Format{Kind: commandspec.FormatJSON}
	for name, c := range map[string]struct {
		f            Format
		answer, want string
		o            Options
	}{
		"json keeps order and digits": {js, `{"b":98765432109876543210,"a":1.10,"c":"<&>"}`, `{"b":98765432109876543210,"a":1.10,"c":"<&>"}` + "\n", Options{}},
		"json escapes controls":       {js, `"a\u009bb\u007f"`, `"a\u009bb\u007f"` + "\n", Options{}},
		"json indents":                {js, `{"a":[1]}`, "{\n  \"a\": [\n    1\n  ]\n}\n", Options{Pretty: true}},
		"table":                       {table(id, owner), `[{"id":"1","owner":{"name":"Bo"}},{"id":"10","owner":null}]`, "ID  OWNER\n1   Bo\n10\n", Options{}},
		"titles of plain fields":      {Format{Kind: commandspec.FormatTable}, `[{"north-east":4,"api_key":"k","builtOn":1}]`, "NORTH EAST  API KEY  BUILT ON\n4           k        1\n", Options{}},
		"table of a page":             {table(id), `{"rows":[{"id":"1"}],"total":3}`, "ID\n1\n", Options{Rows: ".rows"}},
		"table of a null page":        {table(id), `{"rows":null,"total":3}`, "ID\n", Options{Rows: ".rows"}},
		"table of edges":              {table(id), `{"edges":[{"node":{"id":"1"}}]}`, "ID\n1\n", Options{Rows: "[.edges[].node]"}},
		"table, digits and times":     {table(Column{Title: "N", Path: ".n"}, Column{Title: "AT", Path: ".at"}), `{"n":1234567890123456789.50,"at":"2026-01-08T12:00:00Z"}`, "N                       AT\n1234567890123456789.50  2d ago\n", Options{}},
		"table without headers":       {table(id), `[{"id":"1"}]`, "1\n", Options{NoHeaders: true}},
		"key-value of an owner":       {Format{Kind: commandspec.FormatKeyValue, Style: commandspec.KVPlain, Key: "o.k", Value: "o.v"}, `[{"o":{"k":"A","v":"1"}}]`, "A=1\n", Options{}},
		"table, --select":             {table(id), `[{"id":"1","createdAt":"x","o":{}}]`, "ID  CREATED\n1   x\n", Options{PlainColumns: true}},
		"table of texts":              {table(id), `["a","b"]`, "a\nb\n", Options{}},
		"table of one number":         {table(id), `1.50`, "1.50\n", Options{}},
		"table keeps one line":        {table(id), `[{"id":"a\nb\u001b[2J\u202e"}]`, "ID\na b[2J\n", Options{}},
		"table of a masked owner":     {table(owner), `[{"owner":"***"}]`, "OWNER\n***\n", Options{Mask: "***"}},
		"template":                    {tmpl("{{range .}}{{.n}};{{end}}"), `[{"n":98765432109876543210},{"n":1.5}]`, "98765432109876543210;1.5;", Options{}},
		"template, zero is false":     {tmpl("{{if .n}}yes{{else}}no{{end}} {{if .f}}yes{{else}}no{{end}}"), `{"n":0,"f":0.0}`, "no no", Options{}},
		"template, verbs":             {tmpl(`{{printf "%.2f %d %05d" .n .n .n}}`), `{"n":3}`, "3.00 3 00003", Options{}},
		"template, compares":          {tmpl(`{{if gt .n 3}}a{{end}}{{if eq .s "x"}}b{{end}}{{if lt .n .m}}c{{end}}`), `{"n":3.5,"m":4,"s":"x"}`, "abc", Options{}},
		"template on a terminal":      {tmpl("{{.}}\n"), `"a\u001b[2Jb"`, "a[2Jb\n", Options{Terminal: true}},
		"dotenv":                      {kv(commandspec.KVDotenv), `[{"k":"A","v":"x y"},{"k":"B","v":null},{"k":"C","v":1.50}]`, "A='x y'\nB=''\nC=1.50\n", Options{}},
		"json object":                 {kv(commandspec.KVJSON), `[{"k":"B","v":"1"},{"k":"A","v":null}]`, `{"B":"1","A":null}` + "\n", Options{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := write(t, c.f, c.answer, c.o)
			if err != nil || got != c.want {
				t.Errorf("got %q, %v\nwant %q", got, err, c.want)
			}
		})
	}
}

// What a format cannot say whole is refused, and nothing of it is written.
func TestFormatsRefuse(t *testing.T) {
	t.Parallel()
	kv := func(style, key string) Format {
		return Format{Kind: commandspec.FormatKeyValue, Style: style, Key: key, Value: "v"}
	}
	for name, c := range map[string]struct {
		f            Format
		answer, says string
	}{
		"a command for a shell":       {kv(commandspec.KVShell, "k"), `[{"k":"A","v":"1"},{"k":"x;rm","v":"1"}]`, "not a name"},
		"a missing key":               {kv(commandspec.KVDotenv, "k"), `[{"v":"1"}]`, "no field k"},
		"a null key":                  {kv(commandspec.KVDotenv, "k"), `[{"k":null,"v":"1"}]`, "null or missing"},
		"a value jq dropped":          {kv(commandspec.KVDotenv, "k"), `[{"k":"A"}]`, "no field v"},
		"a template's field":          {Format{Kind: commandspec.FormatTemplate, Template: "{{.a}}"}, `{"b":1}`, "no entry"},
		"a key twice":                 {kv(commandspec.KVJSON, "k"), `[{"k":"A","v":"1"},{"k":"A","v":"2"}]`, "two rows"},
		"a masked key":                {kv(commandspec.KVJSON, "k"), `[{"k":"***","v":"1"}]`, "masked"},
		"a key in a text":             {kv(commandspec.KVJSON, "k.a"), `[{"k":"secret-value","v":"1"}]`, "no object"},
		"rows of objects":             {table(), `[{"o":{}}]`, "no plain fields"},
		"a path over a text":          {table(Column{Title: "A", Path: ".a.b"}), `[{"a":"secret-value"}]`, "does not fit"},
		"objects beside plain values": {Format{Kind: commandspec.FormatTable}, `[{"a":1},5]`, "some are not"},
		"a line break, plain":         {Format{Kind: commandspec.FormatKeyValue, Style: commandspec.KVPlain, Key: "k", Value: "v"}, `[{"k":"CERT","v":"secret-value\n"}]`, "the value of CERT has a line break"},
		"a template's range":          {Format{Kind: commandspec.FormatTemplate, Template: "x{{range .a}}{{end}}"}, `{"a":"secret-value"}`, "range"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := write(t, c.f, c.answer, Options{Mask: "***"})
			if err == nil || !strings.Contains(err.Error(), c.says) || got != "" {
				t.Fatalf("wrote %q, %v; want an error with %q", got, err, c.says)
			}
			if strings.Contains(err.Error(), "secret-value") {
				t.Errorf("the error quotes the answer: %v", err)
			}
		})
	}
}

// P16: a null in a template was "<nil>" or "<no value>", which a script takes for
// a text. It is empty, false, and said, as in the key-value formats.
func TestRegressionNullInATemplate(t *testing.T) {
	t.Parallel()
	const answer = `{"a":null,"b":"x","n":0,"list":[1,null],"o":{"k":null}}`
	for text, c := range map[string]struct {
		want  string
		nulls int
	}{
		"[{{.a}}]":                                  {"[]", 1},
		"{{.a}}{{.a}}{{.o.k}}":                      {"", 3},
		"{{if .a}}yes{{else}}no{{end}}":             {"no", 0},
		"{{range .a}}x{{else}}none{{end}}":          {"none", 0},
		"{{with .a}}x{{else}}none{{end}}":           {"none", 0},
		"{{range .list}}<{{.}}>{{end}}":             {"<1><>", 1},
		`{{printf "%s|%v|%5s|%q" .a .a .a .a}}`:     {"||     |", 4},
		`{{or .a "none"}}`:                          {"none", 0},
		`{{if eq .a .o.k}}same{{end}}`:              {"same", 0},
		`{{if eq .a "" .b}}x{{else}}differs{{end}}`: {"differs", 0},
		`{{if ne .a .b}}differs{{end}}{{len .a}}`:   {"differs0", 0},
		"{{.b}}{{.n}}":                              {"x0", 0},
		"{{print .a}}{{println .a}}":                {"\n", 2},
	} {
		notes := []string{}
		got, err := write(t, Format{Name: "t", Kind: commandspec.FormatTemplate, Template: text}, answer, Options{Note: func(n string) { notes = append(notes, n) }})
		want := []string{}
		if c.nulls > 0 {
			want = []string{fmt.Sprintf("%d value(s) are null, written as empty text", c.nulls)}
		}
		if err != nil || got != c.want || !slices.Equal(notes, want) {
			t.Errorf("%s: %q, %v and %q; want %q and %q", text, got, err, notes, c.want, want)
		}
	}
	if got, err := write(t, Format{Name: "t", Kind: commandspec.FormatTemplate, Template: "{{.a.b}}"}, answer, Options{}); err == nil || got != "" || strings.Contains(err.Error(), "output.") {
		t.Errorf("a field of a null: %q, %v", got, err)
	}
}

func TestGoFormat(t *testing.T) {
	t.Parallel()
	f := Format{Name: "ids", Kind: commandspec.FormatGo, Render: func(w io.Writer, rows []any) error {
		b, err := Marshal(rows)
		_, _ = w.Write(b)
		return err
	}}
	for answer, want := range map[string]string{`{"rows":[{"b":1,"a":2}]}`: `[{"b":1,"a":2}]`, `null`: `null`} {
		if got, err := write(t, f, answer, Options{Rows: ".rows"}); err != nil || got != want {
			t.Errorf("%s: got %q, %v", answer, got, err)
		}
	}
}

func TestJQStopsWithTheRun(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	f := table(Column{Title: "A", Path: "def f: f; f"})
	if err := f.Write(io.Discard, map[string]any{"a": 1}, Options{Context: ctx}); err == nil {
		t.Error("an endless path ended")
	}
}

func TestRelative(t *testing.T) {
	t.Parallel()
	for ago, want := range map[time.Duration]string{0: "just now", 5 * time.Minute: "5m ago", 47 * time.Hour: "47h ago", 59 * day: "59d ago", 90 * day: "3mo ago", 800 * day: "2y ago", -3 * time.Hour: "in 3h", -time.Second: "in a moment"} {
		if got := relative(now, now.Add(-ago)); got != want {
			t.Errorf("%v: %q, want %q", ago, got, want)
		}
	}
}
