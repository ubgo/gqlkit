package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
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
	MaskWhen(data, []string{".values[].value", ".secret"}, nil, "***")
	var b bytes.Buffer
	_ = WriteJSONLine(&b, data)
	if got := b.String(); got != `{"values":[{"key":"A","value":"***"},{"key":"B","value":null}],"secret":"***"}`+"\n" {
		t.Fatalf("got %s", got)
	}
	list := decode(t, `[{"id":1,"secret":"x"}]`)
	MaskWhen(list, []string{".[].secret"}, nil, "***")
	b.Reset()
	_ = WriteJSONLine(&b, list)
	if !strings.Contains(b.String(), `"secret":"***"`) {
		t.Fatalf("list mask: %s", b.String())
	}
	keyed := decode(t, `{"a":{"secret":"x"}}`)
	MaskKeysWhen(keyed, NamedSecrets{Keys: map[string]bool{"secret": true}}, "***")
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
		if got := MaskWhen(decode(t, in), []string{"."}, nil, "***"); got != want {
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

// TestRelative (blind test 7, I83): a span is worked out from the two times,
// never as one time.Duration, which holds 292 years and gave "in a moment"
// for 9999-12-31, the usual "never". Every step of the units, both ways, and
// every century from year 1 to 9999.
func TestRelative(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 19, 12, 0, 0, 5, time.UTC)
	for d, want := range map[time.Duration]string{
		0: "just now", 1: "just now", -1: "in a moment", 59 * time.Second: "just now", -59 * time.Second: "in a moment", 60 * time.Second: "1m ago", -60 * time.Second: "in 1m", 60*time.Second - 1: "just now", -60*time.Second + 1: "in a moment",
		5 * time.Minute: "5m ago", time.Hour - 1: "59m ago", 3 * time.Hour: "3h ago", -2 * time.Hour: "in 2h", 48*time.Hour - 1: "47h ago", 72 * time.Hour: "3d ago", 59 * day: "59d ago", 60 * day: "2mo ago", -729 * day: "in 24mo",
	} {
		if got := Relative(now, now.Add(-d)); got != want {
			t.Errorf("%v before now is %q, want %q", d, got, want)
		}
	}
	for text, want := range map[string]string{
		"9999-12-31T23:59:59Z": "in 7973y", "0001-01-01T00:00:00Z": "2025y ago", "2319-06-01T00:00:00Z": "in 292y", "1734-01-01T00:00:00Z": "292y ago",
		"2028-12-19T12:00:01Z": "in 2y", "2028-12-19T11:59:59Z": "in 24mo", "2024-12-19T12:00:00Z": "2y ago", "2024-12-19T12:00:01Z": "24mo ago", "9999-12-31T23:59:59-23:00": "in 7973y",
	} {
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}
		if got := Relative(now, at); got != want {
			t.Errorf("%s is %q, want %q", text, got, want)
		}
	}
	for y := 1; y <= 9999; y++ {
		at := time.Date(y, 12, 19, 12, 0, 0, 5, time.UTC)
		want := strconv.Itoa(2026-y) + "y ago"
		if y > 2026 {
			want = "in " + strconv.Itoa(y-2026) + "y"
		}
		if y < 2025 || y > 2027 {
			if got := timeCell(at.Format(time.RFC3339Nano), Options{TimeMode: commandspec.TimeRelative, Now: func() time.Time { return now }}); got != want {
				t.Errorf("the year %d is %q, want %q", y, got, want)
			}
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

// TestTableWithoutColumns: what a table shows when nobody chose columns.
func TestTableWithoutColumns(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ data, want string }{
		// Counts per user printed empty lines.
		"an object of objects is a row per key": {
			`{"alice":{"open":2,"done":1},"bob":{"open":0,"done":3}}`,
			"KEY    OPEN  DONE\nalice  2     1\nbob    0     3\n",
		},
		// A union list had only the first row's fields, so a User row after
		// a Todo row showed empty cells.
		"a mixed list has every row's fields, as they first appear": {
			`[{"__typename":"Todo","id":"1","text":"Buy milk"},{"__typename":"User","id":"2","name":"Ann","tags":["x"]}]`,
			"TYPENAME  ID  TEXT      NAME\nTodo      1   Buy milk\nUser      2             Ann\n",
		},
	} {
		var b bytes.Buffer
		if err := Write(&b, decode(t, tc.data), Options{Format: commandspec.Format{Kind: commandspec.FormatTable}}); err != nil {
			t.Fatal(err)
		}
		if b.String() != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, b.String(), tc.want)
		}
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
	MaskKeysWhen(keyed, NamedSecrets{Keys: map[string]bool{"value": true}, When: map[string]string{"value": "secret"}}, "***")
	b.Reset()
	_ = WriteJSONLine(&b, keyed)
	if b.String() != want {
		t.Errorf("MaskKeysWhen:\n got %s\nwant %s", b.String(), want)
	}
}

// fullDisk refuses every write, like a full disk or a closed pipe.
type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

// The lines format ignored a failed write, so a run into a full disk ended
// with exit 0, and printed an empty line for a value JSON cannot hold.
func TestLinesReportsFailures(t *testing.T) {
	if err := writeLines(fullDisk{}, decode(t, `[{"id":"a"}]`), Options{Format: commandspec.Format{Path: ".id"}}); err == nil {
		t.Error("a failed write was ignored")
	}
	var out bytes.Buffer
	if err := writeLines(&out, decode(t, `[{"id":"a"}]`), Options{Format: commandspec.Format{Path: "[nan]"}}); err == nil {
		t.Errorf("printed %q for a value JSON cannot hold", out.String())
	}
}

// TestMaskWhenListPathHoldsNoList: a secret list's path masks whatever
// stands there: a list item by item, anything else whole. A plain value or
// an object there printed as it was.
func TestMaskWhenListPathHoldsNoList(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"codes":["a",null,"b"]}`:            `{"codes":["*",null,"*"]}`,
		`{"codes":"a"}`:                       `{"codes":"*"}`,
		`{"codes":{"x":"a"}}`:                 `{"codes":"*"}`,
		`{"codes":null}`:                      `{"codes":null}`,
		`[{"codes":7},{"codes":[["a"],"b"]}]`: `[{"codes":"*"},{"codes":["*","*"]}]`,
	} {
		v, err := Decode(json.RawMessage(in))
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(MaskWhen(v, []string{".codes[]"}, nil, "*"))
		if err != nil || string(b) != want {
			t.Errorf("%s: %s %v, want %s", in, b, err, want)
		}
	}
}
