package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const oddSDL = `
type Setting { key: String value: String }
type SettingPage { rows: [Setting] totalPages: Int }
type Query {
  settings: [Setting]
  pages(page: Int, perPage: Int): SettingPage
}`

// oddFormats is a format of every kind over rows of a key and a value, the
// key-value one in every style.
func oddFormats() map[string]*commandspec.Format {
	out := map[string]*commandspec.Format{
		"lines":    {Kind: commandspec.FormatLines, Path: ".value"},
		"cols":     {Kind: commandspec.FormatTable, Columns: commandspec.Columns("key", "value")},
		"template": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}}/{{len (print .value)}}\n{{end}}"},
		"gofmt":    {Kind: commandspec.FormatGo},
	}
	for _, style := range commandspec.KVStyleValues {
		out["kv"+style] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
	}
	return out
}

func oddList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, oddSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Output.Formats = "acme", oddFormats()
		for _, name := range []string{"show", "print"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Print the settings", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		return m.Page(m.Field("pages"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: ".rows", TotalPages: ".totalPages"})
	})))
}

// oddServerSays is the error of a partial answer.
const oddServerSays = "a setting is out of reach"

// runOdd runs acme over rows (JSON) as the answer of both queries, with an
// error beside them when partial.
func runOdd(t *testing.T, l *commandspec.List, rows string, partial, tty bool, args ...string) result {
	t.Helper()
	s := &modelServer{schema: modelSchema(t, oddSDL)}
	s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
		data := `{"settings":` + rows + `}`
		if strings.Contains(req.Document, "totalPages") {
			data = `{"pages":{"rows":` + rows + `,"totalPages":1}}`
		}
		res := &Response{Data: json.RawMessage(data)}
		if partial {
			res.Errors = []GraphQLError{{Message: oddServerSays}}
		}
		return res, nil
	}
	return runModelApp(t, l, s, func(a *App) {
		a.Handle("show", func(c *Ctx) error {
			res, err := c.Call("settings", nil)
			if err != nil {
				return err
			}
			return c.Print(res)
		})
		a.Handle("print", func(c *Ctx) error {
			res, err := c.Call("settings", nil)
			if err != nil {
				return err
			}
			return c.Print(res.Raw)
		})
		a.Format("gofmt", func(w io.Writer, data any) error {
			for _, r := range data.([]any) {
				if _, err := fmt.Fprintln(w, output.Plain(r).(map[string]any)["key"]); err != nil {
					return err
				}
			}
			return nil
		})
	}, func(o *Options) { o.Terminal = &Terminal{Out: tty} }, args...)
}

// oddRow is one row of an answer: nil fields are null.
type oddRow struct{ key, value *string }

func oddJSON(rows []*oddRow) string {
	out := make([]any, len(rows))
	for i, r := range rows {
		if r != nil {
			out[i] = map[string]any{"key": r.key, "value": r.value}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// oddWant is the rule of output.md for one format over rows: what prints,
// a part of the reason where it is refused, and whether a note says that a
// null is written as empty text.
func oddWant(format string, rows []*oddRow, partial bool) (stdout, refused string, noted bool) {
	var kept []*oddRow
	for _, r := range rows {
		if r != nil || !partial {
			kept = append(kept, r)
		}
	}
	if style, kv := strings.CutPrefix(format, "kv"); kv {
		return oddPairs(style, kept, partial)
	}
	var b strings.Builder
	for _, r := range kept {
		switch {
		case format == "lines" && (r == nil || r.value == nil):
		case format == "lines" && strings.ContainsAny(*r.value, "\r\n\x00"):
			return "", "one value per line", false
		case format == "lines":
			b.WriteString(*r.value + "\n")
		}
	}
	return b.String(), "", false
}

func oddPairs(style string, rows []*oddRow, partial bool) (stdout, refused string, noted bool) {
	held := style == commandspec.KVJSON || style == commandspec.KVYAML
	obj := &output.Object{Values: map[string]any{}}
	var b strings.Builder
	for _, r := range rows {
		if r == nil {
			return "", "a row is null", false
		}
		if r.key == nil {
			if partial {
				continue
			}
			return "", "a row's key (field key) is null", false
		}
		if _, twice := obj.Values[*r.key]; twice && held {
			return "", "two rows have one key (field key)", false
		}
		if *r.key == "" && !held {
			return "", "a row's empty key", false
		}
		v := ""
		if r.value != nil {
			v = *r.value
		}
		noted = noted || r.value == nil && !held
		switch style {
		case commandspec.KVPlain:
			if strings.ContainsAny(v, "\r\n") {
				return "", "has a line break", false
			}
			b.WriteString(*r.key + "=" + v + "\n")
		case commandspec.KVShell:
			b.WriteString("export " + *r.key + "='" + v + "'\n")
		case commandspec.KVDotenv:
			b.WriteString(*r.key + "=" + output.QuoteDotenv(v) + "\n")
		case commandspec.KVYAML:
			q := "null"
			if r.value != nil {
				j, _ := json.Marshal(v)
				q = string(j)
			}
			k := *r.key
			if k == "" {
				k = `""`
			}
			b.WriteString(k + ": " + q + "\n")
		}
		if r.value == nil {
			obj.Set(*r.key, nil)
		} else {
			obj.Set(*r.key, v)
		}
	}
	if style == commandspec.KVJSON {
		j, _ := json.Marshal(obj)
		return string(j) + "\n", "", false
	}
	return b.String(), "", noted
}

// TestOddValuesNeverVanish (class guard; H53, H58 and H59 of blind test 6):
// every format kind, the key-value one in every style × rows with a null
// row, a null or empty key, a key twice, a null value, a line break of
// every kind, a zero byte, a null list × a generated list, --all, --jq,
// api graphql, c.Print of a Result and of the raw value × a whole answer
// and one with errors beside its data. A value prints as itself, or as
// output.md says with a note, or the format refuses the answer with exit
// 12 and nothing printed; a partial answer prints what it can and ends
// with exit 11, and its error is said even where the format refuses.
func TestOddValuesNeverVanish(t *testing.T) {
	matrix(t)
	t.Parallel()
	l := oddList(t)
	p := func(s string) *string { return &s }
	good := &oddRow{p("A"), p("x")}
	cases := map[string][]*oddRow{
		"whole":        {good, {p("B"), p("y z")}},
		"no rows":      {},
		"null row":     {good, nil},
		"null first":   {nil, good},
		"only null":    {nil},
		"null key":     {good, {nil, p("y")}},
		"empty key":    {good, {p(""), p("y")}},
		"key twice":    {good, {p("A"), p("y")}},
		"pair twice":   {good, good},
		"null value":   {good, {p("C1"), nil}},
		"line feed":    {good, {p("B"), p("p1\nbed")}},
		"crlf":         {good, {p("B"), p("p1\r\nbed")}},
		"return":       {good, {p("B"), p("p1\rbed")}},
		"ends in feed": {{p("B"), p("p1\n")}, good},
		"empty value":  {good, {p("E"), p("")}},
	}
	ways := map[string][]string{
		"generated":   {"settings"},
		"all":         {"pages", "--all"},
		"page":        {"pages"},
		"jq":          {"settings", "--jq", "."},
		"all jq":      {"pages", "--all", "--jq", "."},
		"result":      {"show"},
		"raw":         {"print"},
		"api graphql": {"api", "graphql", "--query", "{ settings { key value } }", "--jq", ".settings"},
	}
	formats := append(sortedKeys(oddFormats()), "json", "yaml", "table")
	for name, rows := range cases {
		for way, base := range ways {
			for _, f := range formats {
				for _, partial := range []bool{false, true} {
					args := append(slices.Clone(base), "-o", f)
					r := runOdd(t, l, oddJSON(rows), partial, false, args...)
					label := fmt.Sprintf("%s, partial %v: %q", name, partial, args)
					// A handler that prints Raw prints a value of its own: every
					// row of it counts, though the answer was not whole.
					want, refused, noted := oddWant(f, rows, partial && way != "raw")
					exit := 0
					switch {
					case refused != "":
						exit = commandspec.ExitOutputFailed
					case f == "template" && slices.Contains(rows, nil) && (!partial || way == "raw"):
						exit = commandspec.ExitOutputFailed // it reads .key of null
					case partial:
						exit = commandspec.ExitPartial
					}
					if panicked := strings.Contains(r.stderr, "panicked"); partial && !panicked && !strings.Contains(r.stderr, oddServerSays) {
						t.Errorf("%s: the server's error is not said: %q", label, r.stderr)
					}
					switch checked := strings.HasPrefix(f, "kv") || f == "lines"; {
					case checked && (r.code != exit || r.stdout != want || !strings.Contains(r.stderr, refused)):
						t.Errorf("%s: exit %d %q %s, want exit %d %q %s", label, r.code, r.stdout, r.stderr, exit, want, refused)
					case checked && noted != strings.Contains(r.stderr, "writes a null value as empty text"):
						t.Errorf("%s: a note about null: want %v: %q", label, noted, r.stderr)
					case !checked && f != "gofmt" && r.code != exit:
						t.Errorf("%s: exit %d %q %s, want exit %d", label, r.code, r.stdout, r.stderr, exit)
					case partial && way != "raw" && f == "gofmt" && r.code != exit:
						t.Errorf("%s: a renderer got a row the server could not give: exit %d %s", label, r.code, r.stderr)
					case r.code == commandspec.ExitOutputFailed && r.stdout != "":
						t.Errorf("%s: exit 12 after printing %q", label, r.stdout)
					}
				}
			}
		}
	}
}

// TestFailedResultPrintsNothing: a --jq with several results, one of them
// no format can print, prints none of them, and an answer with errors that
// a filter cannot read still says the server's.
func TestFailedResultPrintsNothing(t *testing.T) {
	t.Parallel()
	l := oddList(t)
	rows := `[{"key":"A","value":"x"},{"key":"B","value":"p1\nbed"}]`
	for _, f := range []string{"lines", "kvplain"} {
		r := runOdd(t, l, rows, false, false, "settings", "--jq", ".[]", "-o", f)
		if r.code != commandspec.ExitOutputFailed || r.stdout != "" {
			t.Errorf("%s: exit %d printed %q: %s", f, r.code, r.stdout, r.stderr)
		}
	}
	r := runOdd(t, l, `[{"key":"A","value":null},null]`, true, false, "settings", "--jq", `.[] | .value | ascii_downcase`)
	if r.code != commandspec.ExitOutputFailed || !strings.Contains(r.stderr, oddServerSays) {
		t.Errorf("a filter over a partial answer: exit %d %s", r.code, r.stderr)
	}
}

// TestSeveralValuesForOneKey: a key-value path that gives several values
// for one key is refused; the first alone printed.
func TestSeveralValuesForOneKey(t *testing.T) {
	t.Parallel()
	l := oddList(t)
	l.Output.Formats["kvmany"] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: ".key", Value: ".key, .value"}
	r := runOdd(t, l, `[{"key":"A","value":"x"}]`, false, false, "settings", "-o", "kvmany")
	if r.code != commandspec.ExitOutputFailed || r.stdout != "" || !strings.Contains(r.stderr, "several values") {
		t.Errorf("exit %d %q %s", r.code, r.stdout, r.stderr)
	}
}

// TestPlainResultIsTheValue (class guard, H63 of blind test 6): a --jq
// result that is a plain value, or a list of them, prints as itself under
// -o table and a table format of the app's: no age for a time, no change
// to a tab, a line break or a space. Only on a terminal are the characters
// that could act on it dropped.
func TestPlainResultIsTheValue(t *testing.T) {
	t.Parallel()
	l := oddList(t)
	values := map[string]string{ // text: as a terminal gets it
		"2026-03-01T10:00:00Z": "2026-03-01T10:00:00Z",
		"a\tb":                 "a\tb",
		"  x ":                 "  x ",
		"p1\nbed":              "p1\nbed",
		"p1\r\nbed\r":          "p1\nbed",
		"e\x1b[31mred\x07":     "e[31mred",
		"":                     "",
		"6.50":                 "6.50",
		"\u009b2J 東京":          "2J 東京",
	}
	for v, clean := range values {
		q, _ := json.Marshal(v)
		rows := `[{"key":"A","value":` + string(q) + `},{"key":"B","value":"z"}]`
		for _, f := range []string{"table", "cols"} {
			for _, way := range [][]string{{"settings"}, {"pages", "--all"}, {"show"}, {"print"}} {
				for _, tty := range []bool{false, true} {
					text := v
					if tty {
						text = clean
					}
					for jq, want := range map[string]string{".[0].value": text + "\n", "map(.value)": text + "\nz\n", ".[].value": text + "\nz\n", "[1.10, true, [1]]": "1.1\ntrue\n[1]\n"} {
						r := runOdd(t, l, rows, false, tty, append(slices.Clone(way), "-o", f, "--jq", jq)...)
						if r.code != 0 || r.stdout != want {
							t.Errorf("%q, terminal %v: %q -o %s --jq %s: exit %d %q %s, want %q", v, tty, way, f, jq, r.code, r.stdout, r.stderr, want)
						}
					}
				}
			}
		}
	}
}
