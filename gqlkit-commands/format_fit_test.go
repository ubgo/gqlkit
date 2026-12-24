package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// fitSDL answers every shape a format may be asked to print, by queries
// and by the mutations that answer the same.
const fitSDL = `
scalar JSON
type Item { id: ID! name: String owner: Owner }
type Owner { name: String }
type Other { code: Int }
union Hit = Item | Other
type Box { data: Inner }
type Inner { items: [Item!] }
type Rows { rows: [Item!] totalPages: Int }
type Words { rows: [String!] totalPages: Int }
type Deep { data: Rows }
type Query {
  item: Item
  items: [Item]
  hits: [Hit]
  bare: [Item]
  box: Box
  grid: [[Item]]
  matrix: [[Int]]
  words: [String]
  flag: Boolean
  json: JSON
  jsons: [JSON]
  rows(page: Int, perPage: Int): Rows
  wordrows(page: Int, perPage: Int): Words
  deeprows(page: Int, perPage: Int): Deep
}
type Mutation { setitem: Item setitems: [Item] setflag: Boolean setgrid: [[Item]] setbox: Box }`

// fitFormats is a format of every kind, each reading id and name (From
// ones at the answer's .data.items).
var fitFormats = map[string]*commandspec.Format{
	"lines":     {Kind: commandspec.FormatLines, Path: ".id"},
	"kv":        {Kind: commandspec.FormatKeyValue, Key: "id", Value: ".name"},
	"kvjson":    {Kind: commandspec.FormatKeyValue, Key: "id", Value: "name", Style: commandspec.KVJSON},
	"kvfrom":    {Kind: commandspec.FormatKeyValue, From: ".data.items", Key: "id", Value: "name"},
	"each":      {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}}={{.name}}\n{{end}}"},
	"card":      {Kind: commandspec.FormatTemplate, Text: "{{.id}}={{.name}}\n"},
	"cols":      {Kind: commandspec.FormatTable, Columns: commandspec.Columns("id", "name")},
	"colsfrom":  {Kind: commandspec.FormatTable, From: ".data.items", Columns: commandspec.Columns("id", "name")},
	"tablefrom": {Kind: commandspec.FormatTable, From: ".data.items"},
	"gofmt":     {Kind: commandspec.FormatGo},
	"goreads":   {Kind: commandspec.FormatGo, Columns: commandspec.Columns("id", "name")},
}

func fitList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, fitSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Output.Formats = "acme", fitFormats
		m.Add(&commandspec.Command{Name: "show", Kind: commandspec.KindCustom, Summary: "Print a Call's result", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"command"}}})
		m.Add(&commandspec.Command{Name: "print", Kind: commandspec.KindCustom, Summary: "Print a Call's raw value", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"command"}}})
		page := func(field, items, total string) error {
			return m.Page(m.Field(field), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: items, TotalPages: total})
		}
		return errors.Join(m.Select(m.Field("bare"), "owner { name }"), page("rows", ".rows", ".totalPages"), page("wordrows", ".rows", ".totalPages"),
			m.Edit("deeprows", func(c *commandspec.Command) error {
				return errors.Join(m.Select(c, "data { rows { id name } totalPages }"), page("deeprows", ".data.rows", ".data.totalPages"))
			}))
	})))
}

// fitShape is one shape of an answer: the commands that answer it, the
// answer full and the ways it is empty, and the formats that print it.
type fitShape struct {
	name  string
	cmds  []string
	full  string
	empty []string
	fits  []string
	// late: the document does not show what the rows are (a custom scalar,
	// a list of scalars in a page), so a misfit is found in the answer.
	late bool
	// noTable: a table of the rows has nothing to show, so the default one
	// gives way to JSON.
	noTable bool
}

// fitRows are the formats that print a list of items: a From path over a
// list reads the list itself.
var fitRows = []string{"lines", "kv", "kvjson", "each", "cols", "kvfrom", "colsfrom", "tablefrom", "goreads"}

const (
	fitItem  = `{"id":"A1","name":"n1","owner":{"name":"o"}}`
	fitItems = `[` + fitItem + `,{"id":"A2","name":"n2","owner":null}]`
)

var fitShapes = []fitShape{
	{name: "object", cmds: []string{"item", "setitem"}, full: fitItem, fits: []string{"lines", "kv", "kvjson", "card", "cols", "goreads"}},
	{name: "list", cmds: []string{"items", "setitems"}, full: fitItems, empty: []string{"[]", "null"}, fits: fitRows},
	{name: "page", cmds: []string{"rows"}, full: `{"rows":` + fitItems + `,"totalPages":1}`, empty: []string{`{"rows":[],"totalPages":0}`, `{"rows":null,"totalPages":null}`}, fits: fitRows},
	{name: "nested page", cmds: []string{"deeprows"}, full: `{"data":{"rows":` + fitItems + `,"totalPages":1}}`, empty: []string{`{"data":{"rows":[],"totalPages":0}}`, `{"data":null}`}, fits: fitRows},
	{name: "page of words", cmds: []string{"wordrows"}, full: `{"rows":["a","b"],"totalPages":1}`, empty: []string{`{"rows":[],"totalPages":0}`}, fits: []string{"tablefrom"}},
	{name: "rows with no plain field", cmds: []string{"bare"}, full: `[{"owner":{"name":"o"}}]`, empty: []string{"[]"}, noTable: true},
	{name: "box", cmds: []string{"box", "setbox"}, full: `{"data":{"items":` + fitItems + `}}`, empty: []string{`{"data":{"items":[]}}`, `{"data":{"items":null}}`, `{"data":null}`}, fits: []string{"kvfrom", "colsfrom", "tablefrom"}, noTable: true},
	{name: "list of lists", cmds: []string{"grid", "setgrid"}, full: `[` + fitItems + `]`, empty: []string{"[]"}, noTable: true},
	{name: "matrix", cmds: []string{"matrix"}, full: `[[1,2],[3]]`, empty: []string{"[]"}, noTable: true},
	{name: "words", cmds: []string{"words"}, full: `["a","b"]`, empty: []string{"[]"}, fits: []string{"tablefrom"}},
	{name: "plain", cmds: []string{"flag", "setflag"}, full: `true`},
	{name: "JSON object", cmds: []string{"json"}, full: fitItem, late: true, fits: []string{"lines", "kv", "kvjson", "card", "cols", "goreads"}},
	{name: "JSON rows", cmds: []string{"json", "jsons"}, full: fitItems, empty: []string{"[]"}, late: true, fits: fitRows},
	{name: "JSON word", cmds: []string{"json"}, full: `"a"`, late: true},
}

// fitJQ are --jq expressions over an answer that has items, and the shape
// each result has: "own fields" are for the built-in table only, "strange"
// for none.
var fitJQ = map[string]string{
	".": "", "map({n:.id})": "own fields", "map({id,name})": "list", "map(.id)": "words", ".[0]": "object", "to_entries": "own fields",
	"{}": "strange", "{A1:{id:\"x\"}}": "own fields", "[.[]|[.]]": "list of lists", "[]": "none", "empty": "none",
}

// runFit runs a command of fitList over an answer and counts the requests.
func runFit(t *testing.T, l *commandspec.List, answer string, tty bool, args ...string) (r result, sent int) {
	t.Helper()
	field := args[0]
	if field == "show" || field == "print" {
		field = args[1]
	}
	s := &modelServer{schema: modelSchema(t, fitSDL)}
	s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
		return &Response{Data: picked(req.Document, json.RawMessage(`{"`+field+`":`+answer+`}`))}, nil
	}
	r = runModelApp(t, l, s, func(a *App) {
		a.Handle("show", func(c *Ctx) error {
			res, err := c.Call(c.Args[0], nil)
			if err != nil {
				return err
			}
			return c.Print(res)
		})
		a.Handle("print", func(c *Ctx) error {
			res, err := c.Call(c.Args[0], nil)
			if err != nil {
				return err
			}
			return c.Print(res.Raw)
		})
		for _, name := range []string{"gofmt", "goreads"} {
			a.Format(name, func(w io.Writer, data any) error {
				_, err := fmt.Fprintln(w, "go")
				return err
			})
		}
	}, func(o *Options) { o.Terminal = &Terminal{Out: tty} }, args...)
	return r, len(s.requests)
}

// blankRow reports whether a table's output has a line with nothing on it.
func blankRow(out string) bool {
	return slices.ContainsFunc(strings.Split(strings.TrimSuffix(out, "\n"), "\n"), func(l string) bool { return strings.TrimSpace(l) == "" })
}

// TestEveryFormatFitsOrIsRefused (class guard; F62, F63, F64, F70 and F72
// of blind test 5): every format kind (the default, JSON, YAML, the
// built-in table, a table of its own columns, key-value in two styles,
// lines, templates over rows and over one object, a Go renderer that names
// the fields it reads or none; key-value
// and tables with a From path) × every shape of an answer × full and
// empty × a generated query, a mutation, c.Print of a Result and of the
// raw value × --jq. A format that fits prints, with exit 0 and no blank
// row, and prints nothing (or an empty value) for an empty answer. One
// that does not is refused with exit 2 and nothing sent where the document
// shows it, else with exit 12 and nothing printed, saying why. A default
// format never fails.
func TestEveryFormatFitsOrIsRefused(t *testing.T) {
	matrix(t)
	t.Parallel()
	l := fitList(t)
	formats := append([]string{"", "json", "yaml", "table"}, sortedKeys(fitFormats)...)
	for _, sh := range fitShapes {
		for _, f := range formats {
			fits := f == "" || f == "json" || f == "yaml" || f == "gofmt" || f == "table" && !sh.noTable || slices.Contains(sh.fits, f)
			for _, cmd := range sh.cmds {
				for _, way := range []string{"", "show", "print"} {
					args := []string{cmd}
					if way != "" {
						args = []string{way, cmd}
					}
					if f != "" {
						args = append(args, "-o", f)
					}
					for i, answer := range append([]string{sh.full}, sh.empty...) {
						r, sent := runFit(t, l, answer, true, args...)
						label := fmt.Sprintf("%s: %q answered %s", sh.name, args, answer)
						if r.code == commandspec.ExitUsage && strings.Contains(r.stderr, "is not one of") || r.code == commandspec.ExitUsage && strings.Contains(r.stderr, "unknown output format") {
							continue // the command has no table
						}
						raw := way == "print"
						if raw && sh.name == "box" && f == "table" {
							continue // a raw object of objects is a row per key
						}
						if raw && (sh.name == "page" || sh.name == "nested page" || sh.name == "page of words") {
							continue // the raw page: no command's paging gives its rows
						}
						empty := i > 0
						if raw && empty && f != "" && !fits {
							continue // an empty raw value may lack what the format reads
						}
						switch {
						case fits:
							if r.code != 0 || !empty && strings.TrimSpace(r.stdout) == "" || blankRow(r.stdout) && r.stdout != "" {
								t.Errorf("%s: exit %d %q %s, want it printed", label, r.code, r.stdout, r.stderr)
							}
							if empty && (f == "kv" || f == "kvfrom" || f == "lines" || f == "each") && r.stdout != "" || empty && f == "kvjson" && r.stdout != "{}\n" {
								t.Errorf("%s: an empty answer printed %q", label, r.stdout)
							}
						case way == "" && !sh.late:
							if r.code != commandspec.ExitUsage || sent != 0 {
								t.Errorf("%s: exit %d with %d requests, want exit 2 before sending: %q %s", label, r.code, sent, r.stdout, r.stderr)
							}
						case empty && r.code == 0:
							// No rows, and nothing says what they would be.
						default:
							if r.code != commandspec.ExitOutputFailed || r.stdout != "" {
								t.Errorf("%s: exit %d %q %s, want exit 12", label, r.code, r.stdout, r.stderr)
							}
						}
						if r.code != 0 {
							checkFitReason(t, label, sh.name, r.stderr)
						}
					}
				}
			}
		}
	}
	for jq, shape := range fitJQ {
		for _, f := range formats[3:] {
			if shape == "" {
				shape = "list"
			}
			var fits []string
			noTable := shape == "strange"
			for _, sh := range fitShapes {
				if sh.name == shape {
					fits = sh.fits
				}
			}
			for _, cmd := range []string{"items", "setitems", "json", "rows"} {
				answer := fitItems
				args := []string{cmd, "--jq", jq, "-o", f}
				if cmd == "rows" {
					answer = `{"rows":` + fitItems + `,"totalPages":1}`
					args = append(args, "--all")
				}
				r, _ := runFit(t, l, answer, true, args...)
				label := fmt.Sprintf("%q (a %s)", args, shape)
				if r.code == commandspec.ExitUsage {
					continue // json has no table
				}
				switch {
				case shape == "none":
					if r.code != 0 && f != "card" {
						t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
					}
				case f == "gofmt" || f == "table" && !noTable || slices.Contains(fits, f) || (f == "cols") && (shape == "words" || shape == "list of lists"):
					// A plain result, a list of lists too, prints alone.
					if r.code != 0 || blankRow(r.stdout) {
						t.Errorf("%s: exit %d %q %s, want it printed", label, r.code, r.stdout, r.stderr)
					}
				case f == "table" && cmd == "json" || strings.HasSuffix(f, "from"):
					// The runner's own columns read any row with a plain field.
					if r.code == 0 && blankRow(r.stdout) {
						t.Errorf("%s: blank rows with exit 0: %q", label, r.stdout)
					}
				default:
					if r.code != commandspec.ExitOutputFailed || r.stdout != "" {
						t.Errorf("%s: exit %d %q %s, want exit 12", label, r.code, r.stdout, r.stderr)
					}
				}
			}
		}
	}
}

// checkFitReason checks a refusal says what is true of the shape.
func checkFitReason(t *testing.T, label, shape, stderr string) {
	t.Helper()
	plain := slices.Contains([]string{"page of words", "words", "plain", "JSON word"}, shape)
	lists := slices.Contains([]string{"list of lists", "matrix"}, shape)
	for says, holds := range map[string]bool{"a row is a plain value": plain, "is a plain value": plain, "a row is a list": lists, "internal": false} {
		if strings.Contains(stderr, says) && !holds {
			t.Errorf("%s: says %q: %s", label, says, stderr)
		}
	}
}

// TestFormatFitCases are the findings' own command lines, with what they
// print or say.
func TestFormatFitCases(t *testing.T) {
	t.Parallel()
	l := fitList(t)
	for _, tc := range []struct {
		args   []string
		answer string
		exit   int
		want   string // stdout, or a part of stderr
	}{
		{[]string{"wordrows", "--all"}, `{"rows":["a","b"],"totalPages":1}`, 0, "a\nb\n"},
		{[]string{"wordrows", "-o", "table"}, `{"rows":["a","b"],"totalPages":1}`, 0, "a\nb\n"},
		{[]string{"grid", "--jq", ".[0][0].id"}, `[` + fitItems + `]`, 0, "\"A1\"\n"},
		{[]string{"grid", "-o", "lines"}, "", 2, "it reads .id of each row, and a row is a list"},
		{[]string{"setflag", "-o", "cols"}, "", 2, "it reads .id of each row, and a row is a plain value"},
		{[]string{"box", "-o", "cols"}, "", 2, "it reads .id, which the rows do not have"},
		{[]string{"box", "--select", "data { __typename }", "-o", "kvfrom"}, "", 2, "it reads .data.items, which the answer does not have"},
		{[]string{"items", "--select", "id", "-o", "cols"}, "", 2, "it reads .name, which the rows do not have"},
		{[]string{"api", "graphql", "--query", "{ items { id name } flag }", "-o", "cols"}, "", 2, "it reads .id, which the rows do not have"},
		{[]string{"items", "--jq", "map({n:.id})", "-o", "table"}, fitItems, 0, "N\nA1\nA2\n"},
		{[]string{"items", "--jq", "map({n:.id})", "-o", "cols"}, fitItems, 12, "a row of the --jq result has no field the cols format's columns read"},
		{[]string{"items", "--jq", "{}", "-o", "table"}, fitItems, 12, "the rows have no plain fields to show in a table; use -o json"},
		{[]string{"json", "-o", "lines"}, `[{"id":"1"}]`, 0, "1\n"},
		{[]string{"box", "-o", "kvfrom", "--jq", "."}, `{"data":{"items":[]}}`, 0, ""},
		{[]string{"json", "-o", "kvfrom"}, `{"data":[1]}`, 12, "it reads .data.items, which the answer does not have"},
		{[]string{"hits", "--select", "... on Item { id name } ... on Other { code }", "-o", "lines"}, `[{"code":1}]`, 0, ""},
		{[]string{"hits", "--select", "... on Item { id name } ... on Other { code }", "-o", "cols"}, `[{"code":1},{"id":"A1","name":"n1"}]`, 0, "ID  NAME\n\nA1  n1\n"},
	} {
		r, sent := runFit(t, l, tc.answer, true, tc.args...)
		out := r.stdout
		if tc.exit != 0 {
			out = r.stderr
		}
		if r.code != tc.exit || tc.exit == 0 && out != tc.want || !strings.Contains(out, tc.want) || tc.exit == 2 && sent != 0 {
			t.Errorf("%q: exit %d (%d requests) %q %s, want exit %d and %q", tc.args, r.code, sent, r.stdout, r.stderr, tc.exit, tc.want)
		}
	}
}

// TestPrettyAlwaysIndentsEveryRun (class guard, F68 of blind test 5): each
// Output.Pretty × a terminal or a pipe × how JSON is named × a scalar's,
// an object's and a list's command: always indents unless --json asks for
// one line, beside -o json too (I54 of blind test 7: only --json alone was
// tried), never does not, and the default follows the terminal.
func TestPrettyAlwaysIndentsEveryRun(t *testing.T) {
	t.Parallel()
	for _, pretty := range []string{commandspec.PrettyTTY, commandspec.PrettyAlways, commandspec.PrettyNever} {
		l := fitList(t)
		l.Output.Pretty = pretty
		for _, tty := range []bool{false, true} {
			for _, flag := range [][]string{nil, {"-o", "json"}, {"--json"}, {"--jq", "."}, {"-o", "json", "--json"}, {"--json", "-o", "json"}, {"--json", "--jq", "."}, {"-o", "json", "--json", "--jq", "."}} {
				for cmd, answer := range map[string]string{"item": fitItem, "setitem": fitItem, "items": fitItems} {
					if cmd == "items" && tty && flag == nil {
						continue // a table
					}
					r, _ := runFit(t, l, answer, tty, append([]string{cmd}, flag...)...)
					want := (pretty == commandspec.PrettyAlways || pretty == commandspec.PrettyTTY && tty) && !slices.Contains(flag, "--json")
					if got := strings.Contains(r.stdout, "\n  "); r.code != 0 || got != want {
						t.Errorf("%s, terminal %v, %s %q: indented %v, want %v: %q %s", pretty, tty, cmd, flag, got, want, r.stdout, r.stderr)
					}
				}
			}
		}
	}
}
