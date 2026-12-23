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

const wholeSDL = `
type Item { id: ID! name: String! }
type Rows { rows: [Item!] totalPages: Int }
type Deep { data: Rows }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Node { id: ID! name: String! }
type Edge { node: Node! }
type Conn { edges: [Edge!]! pageInfo: PageInfo! }
type Box { inner: Inner }
type Inner { items: [Item!] }
type Query {
  object: Item list: [Item!]! grid: [[Item!]!]! word: String! words: [String!]!
  pages(page: Int, perPage: Int): Rows! rowpages(page: Int, perPage: Int): Rows! deep(page: Int, perPage: Int): Deep!
  conn(first: Int, after: String): Conn!
  box: Box
}
type Mutation { setobject: Item setlist: [Item!]! setgrid: [[Item!]!]! setword: String! setwords: [String!]! setbox: Box }`

// wholeShape is a command whose answer, or the rows of it, is one secret:
// the field marked and how many masks stand for its rows.
type wholeShape struct {
	cmd, secret, answer string
	rows                int
	paged               bool
	// from: the rows are at .inner.items, below the secret.
	from bool
}

const (
	wholeItem  = `{"id":"S1","name":"S2"}`
	wholeItems = `[` + wholeItem + `,` + wholeItem + `]`
)

var wholeShapes = []wholeShape{
	{cmd: "object", secret: "Query.object", answer: wholeItem, rows: 1},
	{cmd: "list", secret: "Query.list", answer: wholeItems, rows: 2},
	{cmd: "grid", secret: "Query.grid", answer: "[" + wholeItems + "]", rows: 1},
	{cmd: "word", secret: "Query.word", answer: `"S1"`, rows: 1},
	{cmd: "words", secret: "Query.words", answer: `["S1","S2"]`, rows: 2},
	{cmd: "pages", secret: "Query.pages", answer: `{"rows":` + wholeItems + `,"totalPages":1}`, rows: 2, paged: true},
	{cmd: "rowpages", secret: "Rows.rows", answer: `{"rows":` + wholeItems + `,"totalPages":1}`, rows: 2, paged: true},
	{cmd: "deep", secret: "Deep.data", answer: `{"data":{"rows":` + wholeItems + `,"totalPages":1}}`, rows: 2, paged: true},
	{cmd: "conn", secret: "Edge.node", answer: `{"edges":[{"node":` + wholeItem + `},{"node":` + wholeItem + `}],"pageInfo":{"hasNextPage":false,"endCursor":"c"}}`, rows: 2, paged: true},
	{cmd: "conn", secret: "Conn.edges", answer: `{"edges":[{"node":` + wholeItem + `},{"node":` + wholeItem + `}],"pageInfo":{"hasNextPage":false,"endCursor":"c"}}`, rows: 2, paged: true},
	{cmd: "box", secret: "Box.inner", answer: `{"inner":{"items":` + wholeItems + `}}`, rows: 1, from: true},
	{cmd: "setobject", secret: "Mutation.setobject", answer: wholeItem, rows: 1},
	{cmd: "setlist", secret: "Mutation.setlist", answer: wholeItems, rows: 2},
	{cmd: "setgrid", secret: "Mutation.setgrid", answer: "[" + wholeItems + "]", rows: 1},
	{cmd: "setword", secret: "Mutation.setword", answer: `"S1"`, rows: 1},
	{cmd: "setwords", secret: "Mutation.setwords", answer: `["S1","S2"]`, rows: 2},
	{cmd: "setbox", secret: "Box.inner", answer: `{"inner":{"items":` + wholeItems + `}}`, rows: 1, from: true},
}

var wholeFormats = map[string]*commandspec.Format{
	"ids":      {Kind: commandspec.FormatLines, Path: ".id"},
	"self":     {Kind: commandspec.FormatLines, Path: "."},
	"cols":     {Kind: commandspec.FormatTable, Columns: commandspec.Columns("id", "name")},
	"colsfrom": {Kind: commandspec.FormatTable, From: ".inner.items", Columns: commandspec.Columns("id", "name")},
	"kv":       {Kind: commandspec.FormatKeyValue, Key: "id", Value: "name"},
	"kvfrom":   {Kind: commandspec.FormatKeyValue, From: ".inner.items", Key: "id", Value: "name"},
	"each":     {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}}\n{{end}}"},
	"card":     {Kind: commandspec.FormatTemplate, Text: "{{.id}}\n"},
	"dot":      {Kind: commandspec.FormatTemplate, Text: "{{.}}\n"},
	"gofmt":    {Kind: commandspec.FormatGo},
}

func wholeList(t *testing.T, sh wholeShape, show bool) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, wholeSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Output.Formats, m.Secrets.Fields = "acme", wholeFormats, []string{sh.secret}
		if show {
			m.Field(sh.cmd).Secrets = commandspec.SecretsShow
		}
		m.Add(&commandspec.Command{Name: "show", Kind: commandspec.KindCustom, Summary: "Print a Call's result", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		page := func(field, items, total string) error {
			return m.Page(m.Field(field), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: items, TotalPages: total})
		}
		return errors.Join(page("pages", ".rows", ".totalPages"), page("rowpages", ".rows", ".totalPages"),
			m.Select(m.Field("deep"), "data { rows { id name } totalPages }"), page("deep", ".data.rows", ".data.totalPages"),
			m.Page(m.Field("conn"), commandspec.PagingSpec{Style: commandspec.PagingRelay}),
			m.Select(m.Field("box"), "inner { items { id name } }"), m.Select(m.Field("setbox"), "inner { items { id name } }"))
	})))
}

// TestWholeSecretPrintsMaskedOrIsRefused (class guard, H5 of blind test
// 6): an answer that is one secret, or whose rows are (a root field, a
// page, a page's items, an edge or its node, the object a From path leads
// through) × an object, a list, a list of lists, a scalar, a list of
// scalars, four kinds of pages × query and mutation × every format kind and
// the default × pipe and terminal × one page and --all × a generated run
// and c.Print of its Result × masked, --show-secrets and SecretsShow. A
// run prints a mask for every row and exits 0, or is refused with exit 2
// before anything is sent: never exit 12 once a mutation ran, never exit 0
// with the rows left out, and no part of the secret shows.
func TestWholeSecretPrintsMaskedOrIsRefused(t *testing.T) {
	matrix(t)
	t.Parallel()
	formats := append([]string{"", "json", "yaml", "table"}, sortedKeys(wholeFormats)...)
	for _, sh := range wholeShapes {
		for _, mode := range []string{"masked", "--show-secrets", "SecretsShow"} {
			l := wholeList(t, sh, mode == "SecretsShow")
			ways := [][]string{{sh.cmd}, {"show"}}
			if sh.paged {
				ways = append(ways, []string{sh.cmd, "--all"})
			}
			for _, way := range ways {
				for _, f := range formats {
					for _, tty := range []bool{false, true} {
						args := slices.Clone(way)
						if f != "" {
							args = append(args, "-o", f)
						}
						if mode == "--show-secrets" {
							args = append(args, mode)
						}
						r, sent := runWhole(t, l, sh, tty, args...)
						label := fmt.Sprintf("%s secret, %s, terminal %v: %q", sh.secret, mode, tty, args)
						checkWhole(t, label, sh, mode == "masked", way[0] == "show", f, r, sent)
					}
				}
			}
		}
	}
}

func runWhole(t *testing.T, l *commandspec.List, sh wholeShape, tty bool, args ...string) (r result, sent int) {
	t.Helper()
	s := &modelServer{schema: modelSchema(t, wholeSDL)}
	s.fail = func(int, Request, *Response) (*Response, error) {
		return &Response{Data: json.RawMessage(`{"` + sh.cmd + `":` + sh.answer + `}`)}, nil
	}
	r = runModelApp(t, l, s, func(a *App) {
		a.Handle("show", func(c *Ctx) error {
			res, err := c.Call(sh.cmd, nil)
			if err != nil {
				return err
			}
			return c.Print(res)
		})
		a.Format("gofmt", func(w io.Writer, data any) error { return json.NewEncoder(w).Encode(data) })
	}, func(o *Options) { o.Terminal = &Terminal{Out: tty} }, args...)
	return r, len(s.requests)
}

func checkWhole(t *testing.T, label string, sh wholeShape, masked, printed bool, f string, r result, sent int) {
	t.Helper()
	switch {
	case r.code == commandspec.ExitUsage && f != "":
		if sent > 0 {
			t.Errorf("%s: refused after it was sent: %s", label, r.stderr)
		}
		return
	case r.code == commandspec.ExitOutputFailed && printed && f != "" && r.stdout == "":
		return // the handler sent the request before it named what to print
	case r.code != 0:
		t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
		return
	}
	if !masked {
		return
	}
	if strings.Contains(r.stdout+r.stderr, "S1") || strings.Contains(r.stdout+r.stderr, "S2") {
		t.Errorf("%s: printed the secret: %q", label, r.stdout)
	}
	// JSON and YAML print the answer's own shape, --all its items.
	want := sh.rows
	if n := strings.Count(r.stdout, "••••••"); n == 0 || n != want && (f == "ids" || f == "self" || f == "cols" || f == "table" || f == "gofmt") {
		t.Errorf("%s: %d masks for %d rows: %q", label, n, want, r.stdout)
	}
	if f == "ids" || f == "self" && !sh.from {
		if r.stdout != strings.Repeat("••••••\n", want) {
			t.Errorf("%s: %q, want one mask on each line", label, r.stdout)
		}
	}
}

// TestWholeSecretConditional: a row secret only where its condition says
// so is a mask in a table and a lines format, beside the rows that show.
func TestWholeSecretConditional(t *testing.T) {
	t.Parallel()
	const sdl = `
type Node { id: ID! name: String! }
type Edge { node: Node! locked: Boolean! }
type Conn { edges: [Edge!]! totalPages: Int! }
type Query { conn(page: Int, perPage: Int): Conn! }`
	l := decodeList(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields, m.Secrets.When = "acme", []string{"Edge.node"}, map[string]string{"Edge.node": "locked"}
		m.Output.Formats = map[string]*commandspec.Format{"ids": wholeFormats["ids"], "kv": wholeFormats["kv"]}
		return errors.Join(m.Select(m.Field("conn"), "edges { locked node { id name } } totalPages"),
			m.Page(m.Field("conn"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: "[.edges[].node]", TotalPages: ".totalPages"}))
	})))
	const answer = `{"conn":{"edges":[{"locked":true,"node":{"id":"S1","name":"S2"}},{"locked":false,"node":{"id":"n2","name":"two"}}],"totalPages":1}}`
	for f, want := range map[string]string{"table": "ID      NAME\n••••••\nn2      two\n", "ids": "••••••\nn2\n", "kv": "a row's key (id) is or may be a secret"} {
		for _, all := range [][]string{nil, {"--all"}} {
			s := &modelServer{schema: modelSchema(t, sdl)}
			s.fail = func(int, Request, *Response) (*Response, error) { return &Response{Data: json.RawMessage(answer)}, nil }
			r := runModelApp(t, l, s, nil, nil, append([]string{"conn", "-o", f}, all...)...)
			if f == "kv" && (r.code != commandspec.ExitUsage || len(s.requests) > 0 || !strings.Contains(r.stderr, want)) || f != "kv" && (r.code != 0 || r.stdout != want) {
				t.Errorf("-o %s %v: exit %d %q %s, want %q", f, all, r.code, r.stdout, r.stderr, want)
			}
		}
	}
}

// TestOwnColumnsAreAllAskedFor (class guard, H4 of blind test 6): a
// command's own columns, one or all of a field its document does not ask
// for × the first and the last × a query, a page, a mutation × the
// default and a named table × pipe and terminal. A named table is refused
// with exit 2 before anything is sent; a default one gives way to JSON, so
// a run without -o never fails; --select brings its own columns; a jq or
// Go column is not judged.
func TestOwnColumnsAreAllAskedFor(t *testing.T) {
	t.Parallel()
	columns := map[string][]commandspec.Column{
		"last":     commandspec.Columns("id", "zork"),
		"first":    commandspec.Columns("zork", "id"),
		"nested":   {{Title: "ID", Path: ".id"}, {Title: "DEEP", Path: ".zork.name"}},
		"all":      commandspec.Columns("zork"),
		"fits":     commandspec.Columns("id", "name"),
		"other jq": {{Title: "ID", Path: ".id"}, {Title: "ANY", Path: `.zork // "-"`}},
	}
	for name, cols := range columns {
		fits := name == "fits" || name == "other jq"
		for _, sh := range []wholeShape{{cmd: "list", answer: wholeItems}, {cmd: "pages", answer: `{"rows":` + wholeItems + `,"totalPages":1}`, paged: true}, {cmd: "setlist", answer: wholeItems}} {
			sh.secret = "Query.word"
			l := wholeList(t, sh, false)
			for _, c := range l.Commands {
				if c.Name == sh.cmd {
					c.Output = &commandspec.CommandOutput{Columns: cols}
				}
			}
			for _, tail := range [][]string{nil, {"-o", "table"}, {"--select", "id"}, {"--select", "id", "-o", "table"}, {"--all"}, {"--all", "-o", "table"}} {
				if slices.Contains(tail, "--all") && !sh.paged {
					continue
				}
				for _, tty := range []bool{false, true} {
					args := append([]string{sh.cmd}, tail...)
					r, sent := runWhole(t, l, sh, tty, args...)
					label := fmt.Sprintf("%s, terminal %v: %q", name, tty, args)
					named, own := slices.Contains(tail, "table"), !slices.Contains(tail, "--select")
					switch {
					case named && own && !fits:
						if r.code != commandspec.ExitUsage || sent > 0 || !strings.Contains(r.stderr, "zork") {
							t.Errorf("%s: exit %d after %d requests: %q %s", label, r.code, sent, r.stdout, r.stderr)
						}
					case r.code != 0 || !strings.Contains(r.stdout, "S1"):
						t.Errorf("%s: exit %d %q %s", label, r.code, r.stdout, r.stderr)
					case own && !fits && (strings.Contains(r.stdout, "ZORK") || !strings.Contains(r.stdout, `"id"`)):
						t.Errorf("%s: a default table that lacks a column's field must give way to JSON: %q", label, r.stdout)
					case tty && (fits || !own) && !strings.HasPrefix(r.stdout, "ID"):
						t.Errorf("%s: no table: %q", label, r.stdout)
					}
				}
			}
		}
	}
}
