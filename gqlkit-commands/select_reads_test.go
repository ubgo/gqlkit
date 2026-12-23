package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestASelectionKeepsWhatIsReadFromIt (class guard, blind test 8, J28, J29):
// a --select without the field that Items filters by printed no rows under a
// table, exit 0, for only --all and --limit were checked; and an alias under
// the name of the cursor's field, or a @skip on it, passed that check, so
// --all skipped rows. Every expression that reads an answer (the cursor,
// Items at two depths, a lines, table, key-value and template format, a
// secret's condition) × the field asked for in every right way, left out,
// aliased away, another field under its name, @skip and @include on it or
// around it.
func TestASelectionKeepsWhatIsReadFromIt(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `
type Row { id: ID! parent: ID! live: Boolean! dead: Boolean! value: String! owner: Owner! boss: Owner! }
type Owner { live: Boolean! dead: Boolean! }
type Page { rows: [Row!]! }
type Query { posts(first: Int, after: ID, on: Boolean): [Row!]! filtered(first: Int, after: ID, on: Boolean): Page! deep(first: Int, after: ID, on: Boolean): Page! plain(on: Boolean): [Row!]! }`,
		commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Output.Formats = map[string]*commandspec.Format{
				"ids": {Kind: commandspec.FormatLines, Path: ".id"}, "cols": {Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "ID", Path: ".id"}}},
				"kv": {Kind: commandspec.FormatKeyValue, Key: "id", Value: "id"}, "text": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}}\n{{end}}"},
			}
			m.Secrets.Fields = []string{"Row.value"}
			m.Secrets.When = map[string]string{"Row.value": "live"}
			return do(
				m.Page(m.Field("posts"), commandspec.PagingSpec{Style: "cursor", Limit: "first", Cursor: "after", Next: ".[-1].id", Items: "."}),
				m.Page(m.Field("filtered"), commandspec.PagingSpec{Style: "cursor", Limit: "first", Cursor: "after", Next: ".rows[-1].id", Items: "[.rows[] | select(.live)]"}),
				m.Page(m.Field("deep"), commandspec.PagingSpec{Style: "cursor", Limit: "first", Cursor: "after", Next: ".rows[-1].id", Items: "[.rows[] | select(.owner.live)]"}),
			)
		}))
	row := func(id, value string) string {
		return `{"id":"` + id + `","parent":"p","live":true,"dead":false,"value":"` + value + `","x":"p","owner":{"live":true,"dead":false},"boss":{"live":true,"dead":false}}`
	}
	rows := "[" + row("1", "one") + "," + row("2", "two") + "]"
	// X is the field, O another of its type.
	right := []string{"X", "X x: O", "... { X }", "... on Row { X }", "X @include(if: true)", "X @skip(if: false)", "X @skip(if: $on) X"}
	never := []string{"O", "x: X", "X @skip(if: true)", "X @include(if: false)", "... @include(if: false) { X }", "... @skip(if: true) { ... { X } }"}
	other := []string{"X: O"}
	maybe := []string{"X @include(if: $on)", "... @skip(if: $on) { X }"}
	for _, c := range []struct {
		reads, field, other, with string // the expression, the field it reads, another, what the selection has beside
		args                      []string
		strict                    bool // the paging's: another field or a variable's condition will not do
	}{
		{"the cursor", "id", "parent", "live", []string{"posts", "--all", "--json"}, true},
		{"the cursor, --limit", "id", "parent", "live", []string{"posts", "--limit", "3", "--json"}, true},
		{"Items, --all", "live", "dead", "id", []string{"filtered", "--all", "--json"}, true},
		{"Items, a table", "live", "dead", "id", []string{"filtered", "-o", "table"}, true},
		{"Items, a default table", "live", "dead", "id", []string{"filtered"}, true},
		{"Items, a lines format", "live", "dead", "id", []string{"filtered", "-o", "ids"}, true},
		{"Items, a template", "live", "dead", "id", []string{"filtered", "-o", "text"}, true},
		{"Items, deeper", "owner { live }", "boss { live }", "id", []string{"deep", "-o", "table"}, true},
		{"a lines format", "id", "parent", "live", []string{"plain", "-o", "ids"}, false},
		{"a table's columns", "id", "parent", "live", []string{"plain", "-o", "cols"}, false},
		{"a key-value format", "id", "parent", "live", []string{"plain", "-o", "kv"}, false},
		{"a template", "id", "parent", "live", []string{"plain", "-o", "text"}, false},
	} {
		run := func(selection string) (result, int, string) {
			selection = strings.NewReplacer("X", c.field, "O", c.other).Replace(selection)
			if strings.Contains(c.field, "{") { // the directive goes before the selection
				for _, d := range []string{"@skip(if: true)", "@skip(if: false)", "@skip(if: $on)", "@include(if: true)", "@include(if: false)", "@include(if: $on)"} {
					selection = strings.ReplaceAll(selection, c.field+" "+d, "owner "+d+" { live }")
				}
				selection = strings.ReplaceAll(selection, c.field+": "+c.other, "owner: "+c.other)
			}
			e := newEnv(t, list)
			e.tty = [3]bool{true, true, true}
			for field, answer := range map[string]string{"posts": rows, "filtered": `{"rows":` + rows + `}`, "deep": `{"rows":` + rows + `}`, "plain": rows} {
				e.fake.on(field, answer)
			}
			r := e.run("", append(slices.Clone(c.args), "--select", c.with+" "+selection)...)
			return r, len(e.fake.requests()), selection
		}
		for _, s := range right {
			if r, _, s := run(s); r.code == commandspec.ExitUsage {
				t.Errorf("%s: --select %q refused: %s", c.reads, s, r.stderr)
			}
		}
		refused := never
		if c.strict {
			refused = slices.Concat(never, other, maybe)
		}
		for _, s := range refused {
			if r, sent, s := run(s); r.code != commandspec.ExitUsage || sent > 0 || r.stdout != "" || c.strict && !strings.Contains(r.stderr, "--select must ask for") {
				t.Errorf("%s: --select %q: exit %d, sent %d, %q %s", c.reads, s, r.code, sent, r.stdout, r.stderr)
			}
		}
	}
	// JSON prints the page, which Items does not read.
	for _, format := range []string{"json", "yaml"} {
		e := newEnv(t, list)
		e.fake.on("filtered", `{"rows":[{"id":"1"}]}`)
		if r := e.run("", "filtered", "-o", format, "--select", "id"); r.code != 0 && format == "json" {
			t.Errorf("-o %s of a page: exit %d %s", format, r.code, r.stderr)
		}
	}
	// A secret is open only where the condition itself says so.
	for selection, open := range map[string]bool{"value live": true, "value": false, "value live: dead": false, "value x: live": false, "value live @skip(if: true)": false, "v: value live": true, "v: value live: dead": false} {
		e := newEnv(t, list)
		answer := `[{"value":"zq-open","v":"zq-open","live":false,"x":false}]`
		if strings.Contains(selection, "@skip") {
			answer = `[{"value":"zq-open"}]` // what a server gives
		}
		e.fake.on("plain", answer)
		r := e.run("", "plain", "--json", "--select", selection)
		if r.code != 0 || strings.Contains(r.stdout, "zq-open") != open {
			t.Errorf("--select %q: exit %d, open %v: %s%s", selection, r.code, open, r.stdout, r.stderr)
		}
	}
}
