package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const tableKeysSDL = `
scalar JSON
type Query { stats: JSON pages(limit: Int, offset: Int): Page }
type Page { items: [JSON!]! }`

// oddKeys are keys data may have, with the title of each: a plain name, and
// every kind that is none.
var oddKeys = map[string]string{
	"north": "NORTH", "northEast": "NORTH EAST", "north-east": "NORTH EAST", "a b": "A B", "p.95": "P.95", "a.b": "A.B", ".a": ".A", "a.": "A.", "7d": "7D", "42": "42",
	"é": "É", "東京": "東京", "नाम": "नाम", "app/name": "APP/NAME", `say "hi"`: `SAY "HI"`, `back\slash`: `BACK\SLASH`, `\(1)`: `\(1)`, "": `""`, " ": `" "`, "$x": "$X", "[0]": "[0]", "a=b": "A=B",
	"x'y": "X'Y", "a|b": "A|B", "line\nbreak": "LINE BREAK", "tab\there": "TAB HERE", "<b>&": "<B>&", "\u2028": `"\u2028"`, "_": "_", "if": "IF", "key": "KEY", "_key": "KEY", "null": "NULL",
}

// TestATableShowsEveryKey (class guard, I38 and I58 of blind test 7): the
// columns a table makes up from the keys of the data show each key's value
// under its name, whatever is in it. Every kind of key × a handler's map, a
// list of them and a struct, an answer of a custom scalar, a page of one,
// --all, a --jq result, a row per key as the outer key and as an inner one,
// and a format with only a From: never exit 12, an empty cell, or another
// key's value.
func TestATableShowsEveryKey(t *testing.T) {
	t.Parallel()
	list := tableKeysList(t)
	for key, title := range oddKeys {
		name, _ := json.Marshal(key)
		// b is a neighbour whose value must stay its own.
		row := fmt.Sprintf(`{%s:"v1","b":"v2"}`, name)
		var held map[string]any
		if err := json.Unmarshal([]byte(row), &held); err != nil {
			t.Fatal(err)
		}
		flat := []string{"v1", "v2"}
		for _, tc := range []struct {
			place  string
			args   []string
			answer string
			print  any
			cells  []string
		}{
			{"a handler's map", []string{"report"}, "", held, flat},
			{"a handler's list", []string{"report"}, "", []map[string]any{held}, flat},
			{"a handler's raw JSON", []string{"report"}, "", json.RawMessage(`[` + row + `]`), flat},
			{"an answer", []string{"stats"}, row, nil, flat},
			{"an answer's list", []string{"stats"}, `[` + row + `]`, nil, flat},
			{"a page", []string{"pages"}, `{"items":[` + row + `]}`, nil, flat},
			{"all pages", []string{"pages", "--limit", "1"}, `{"items":[` + row + `]}`, nil, flat},
			{"a --jq object", []string{"stats", "--jq", "{" + string(name) + `:"v1",b:"v2"}`}, `1`, nil, flat},
			{"a --jq list", []string{"stats", "--jq", "[{" + string(name) + `:"v1",b:"v2"}]`}, `1`, nil, flat},
			{"a row per key, the inner one", []string{"stats"}, `{"outer":` + row + `}`, nil, []string{"outer", "v1", "v2"}},
			{"a row per key, the outer one", []string{"stats"}, `{` + string(name) + `:{"n":"v1","b":"v2"}}`, nil, []string{"", "v1", "v2"}},
			{"rows below the answer", []string{"stats", "-o", "below"}, `{"rows":[` + row + `]}`, nil, flat},
		} {
			args := tc.args
			if !slices.Contains(args, "-o") {
				args = append(slices.Clone(args), "-o", "table")
			}
			s := &modelServer{schema: modelSchema(t, tableKeysSDL)}
			s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
				return &Response{Data: picked(req.Document, json.RawMessage(`{"`+tc.args[0]+`":`+tc.answer+`}`))}, nil
			}
			r := runModelApp(t, decodeList(t, list), s, func(a *App) {
				a.Handle("report", func(c *Ctx) error { return c.Print(tc.print) })
			}, nil, args...)
			label := fmt.Sprintf("key %q in %s", key, tc.place)
			head, body, _ := strings.Cut(r.stdout, "\n")
			if r.code != 0 {
				t.Errorf("%s: exit %d: %s", label, r.code, r.stderr)
				continue
			}
			got := strings.Fields(body)
			want := strings.Fields(strings.Join(tc.cells, " "))
			if tc.cells[0] == "" {
				got = got[max(len(got)-2, 0):] // the key's own text may be blank
			} else if !strings.Contains(head, title) || !strings.Contains(head, "B") {
				t.Errorf("%s: the title is not %q: %q", label, title, head)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s: the cells are %q, want %q: %q", label, got, want, r.stdout)
			}
		}
	}
}

// TestAGoColumnHidesNoMisfit (class guard, I59 of blind test 7): a row with
// none of the fields the table's columns read is exit 12 whether or not one
// of the columns is a Go function: every mix of columns × a command's own
// and a format's × a --jq result, a handler's value × rows with a field of
// theirs, with none, and both. A table of Go columns alone prints, and so
// does a --jq result under the command's own columns: as a table of its own
// fields (J10 of blind test 8), so none is hidden there either.
func TestAGoColumnHidesNoMisfit(t *testing.T) {
	t.Parallel()
	list := tableKeysList(t)
	goCol := commandspec.ColumnFromFunc("GO", func(row map[string]any) string { return fmt.Sprint(len(row)) })
	for _, funcs := range []int{0, 1, 2} {
		for _, paths := range []int{0, 1, 2} {
			if funcs+paths == 0 {
				continue
			}
			cols := append(slices.Repeat([]commandspec.Column{goCol}, funcs), commandspec.Columns("name", "size")[:paths]...)
			for rows, fits := range map[string]bool{`[{"name":"n"}]`: true, `[{"x":1}]`: false, `[{"name":"n"},{"x":1}]`: false, `{"x":1}`: false, `[{"name":null}]`: true} {
				for _, own := range []bool{true, false} {
					for _, args := range [][]string{{"stats", "--jq", rows}, {"report"}, {"stats"}} {
						l := decodeList(t, list)
						c := l.Command(args[0])
						format := "table"
						if c.Output == nil {
							c.Output = &commandspec.CommandOutput{}
						}
						if own {
							c.Output.Columns = cols
						} else {
							format = "x"
							c.Output.Define = map[string]*commandspec.Format{"x": {Kind: commandspec.FormatTable, Columns: cols}}
						}
						s := &modelServer{schema: modelSchema(t, tableKeysSDL)}
						s.fail = func(int, Request, *Response) (*Response, error) {
							return &Response{Data: json.RawMessage(`{"stats":` + rows + `}`)}, nil
						}
						r := runModelApp(t, l, s, func(a *App) {
							a.Handle("report", func(c *Ctx) error { return c.Print(json.RawMessage(rows)) })
						}, nil, append(slices.Clone(args), "-o", format)...)
						want := 0
						if own && len(args) > 1 && !fits && paths > 0 {
							if !strings.Contains(strings.SplitN(r.stdout, "\n", 2)[0], "X") {
								t.Errorf("%d Go and %d path columns, %q: x is hidden: %q", funcs, paths, args, r.stdout)
							}
						} else if !fits && paths > 0 {
							want = commandspec.ExitOutputFailed
						}
						if r.code != want || (r.code == 0) != (r.stdout != "") {
							t.Errorf("%d Go and %d path columns, own %v, %q over %s: exit %d %q %s, want %d", funcs, paths, own, args, rows, r.code, r.stdout, r.stderr, want)
						}
					}
				}
			}
		}
	}
}

func tableKeysList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, tableKeysSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = map[string]*commandspec.Format{"below": {Kind: commandspec.FormatTable, From: ".rows"}}
		m.Add(&commandspec.Command{Name: "report", Kind: commandspec.KindCustom, Summary: "Print rows", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return m.Page(m.Field("pages"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
	}))
}
