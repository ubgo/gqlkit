package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestASelectionKeepsWhatPicksTheRows (class guard, blind test 8, J28): a
// --select without the field a format picks its rows by printed nothing,
// exit 0. The check was of a paged command's Items alone, and its guard
// walked the readers it checked, not every setting that picks rows. Every
// one (Items, a command's From over a list, a list below the answer and one
// a wrapper hands on, a table's and a key-value format's own From, a lines
// Path, a template's if and with) × -o, a default table, --no-headers,
// --all, --limit, each --jq × terminal and pipe × the field there, left out,
// skipped: without it the run is exit 2, names it and sends nothing.
func TestASelectionKeepsWhatPicksTheRows(t *testing.T) {
	t.Parallel()
	const live = "map(select(.live))"
	list := genListWith(t, `
type Row { id: ID! live: Boolean! n: Int! }
type Page { rows: [Row!]! }
type Query { paged(first: Int, after: ID): Page! list: [Row!]! below: Page! nested: Page! plain: [Row!]! wrapped: [Row!]! sorted: [Row!]! }`,
		commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Output.Formats = map[string]*commandspec.Format{
				"rows":  {Kind: commandspec.FormatTable, From: live, Columns: commandspec.Columns("id")},
				"own":   {Kind: commandspec.FormatTable, From: live},
				"pairs": {Kind: commandspec.FormatKeyValue, From: live, Key: "id", Value: "id"},
				"ids":   {Kind: commandspec.FormatLines, Path: "select(.live) | .id"},
				"text":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{if .live}}{{.id}}\n{{end}}{{end}}"},
				"with":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{$r := .}}{{with .live}}{{$r.id}}\n{{end}}{{end}}"},
				"all":   {Kind: commandspec.FormatLines, Path: ".id"},
			}
			for field, from := range map[string]string{"list": live, "below": "[.rows[] | select(.live)]", "nested": ".rows | " + live, "wrapped": live, "sorted": "sort_by(.live)"} {
				m.Field(field).Output = &commandspec.CommandOutput{From: from}
			}
			m.Field("wrapped").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			return m.Page(m.Field("paged"), commandspec.PagingSpec{Style: "cursor", Limit: "first", Cursor: "after", Next: ".rows[-1].id", Items: "[.rows[] | select(.live)]"})
		}))
	run := func(sel string, tty bool, line string) (result, int) {
		if strings.HasPrefix(line, "below") || strings.HasPrefix(line, "nested") {
			sel = "rows { " + sel + " }" // --select is of the answer
		}
		const row = `[{"id":"r1","live":true,"n":1}]`
		e := newEnv(t, list)
		e.tty = [3]bool{tty, tty, tty}
		for _, field := range []string{"list", "plain", "wrapped", "sorted"} {
			e.fake.on(field, row)
		}
		for _, field := range []string{"paged", "below", "nested"} {
			e.fake.on(field, `{"rows":`+row+`}`)
		}
		e.setup = func(a *App) {
			a.Wrap("wrapped", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
		}
		return e.run("", append(strings.Fields(line), "--select", sel)...), len(e.fake.requests())
	}
	var picks, prints []string // lines that need live, and that do not
	for _, c := range []string{"list", "below", "nested", "wrapped", "sorted", "paged"} {
		picks = append(picks, c+" -o table", c+" -o table --no-headers")
		prints = append(prints, c+" -o json", c+" -o yaml", c+" --json", c+" --jq .")
		if c == "list" || c == "wrapped" || c == "sorted" {
			prints = append(prints, c+" -o table --jq .")
		}
	}
	for _, c := range []string{"plain", "wrapped", "sorted"} {
		for _, f := range []string{"rows", "own", "pairs"} {
			picks = append(picks, c+" -o "+f)
		}
		prints = append(prints, c+" -o all")
	}
	for _, c := range []string{"plain", "sorted"} { // what a wrapper adds is not known
		for _, f := range []string{"ids", "text", "with"} {
			picks = append(picks, c+" -o "+f)
		}
	}
	var fails []string // the --jq result is not the rows the format's From picks from
	for _, f := range []string{"rows", "own", "pairs"} {
		fails = append(fails, "plain -o "+f+" --jq .", "below -o "+f+" --jq .rows", "wrapped -o "+f+" --jq .")
	}
	prints = append(prints, "below -o table --jq .rows", "below", "nested", "plain", "plain -o table", "plain -o table --jq .")
	picks = append(picks, "paged -o all", "paged --limit 1", "paged --limit 1 --json", "paged --limit 1 --jq .", "paged --limit 1 -o table --jq .")
	for _, tty := range []bool{true, false} {
		needs := picks
		if tty {
			needs = append(slices.Clone(picks), "list", "wrapped", "sorted", "paged")
		}
		for _, line := range needs {
			for _, sel := range []string{"id live", "id ... { live }"} {
				if r, _ := run(sel, tty, line); r.code != 0 || !strings.Contains(r.stdout, "r1") {
					t.Errorf("tty %v: %s --select %q: exit %d %q %s", tty, line, sel, r.code, r.stdout, r.stderr)
				}
			}
			for _, sel := range []string{"id", "id n", "id x: live", "id live @skip(if: true)"} {
				if r, sent := run(sel, tty, line); r.code != commandspec.ExitUsage || sent > 0 || !strings.Contains(r.stderr, "live") {
					t.Errorf("tty %v: %s --select %q: exit %d, sent %d, %q %s", tty, line, sel, r.code, sent, r.stdout, r.stderr)
				}
			}
		}
		for _, line := range fails {
			if r, _ := run("id live", tty, line); r.code != 0 || !strings.Contains(r.stdout, "r1") {
				t.Errorf("tty %v: %s --select 'id live': exit %d %q %s", tty, line, r.code, r.stdout, r.stderr)
			}
			if r, _ := run("id", tty, line); r.code != commandspec.ExitOutputFailed || r.stdout != "" {
				t.Errorf("tty %v: %s --select id: exit %d %q %s", tty, line, r.code, r.stdout, r.stderr)
			}
		}
		for _, line := range prints {
			if r, _ := run("id", tty, line); r.code != 0 || !strings.Contains(r.stdout, "r1") {
				t.Errorf("tty %v: %s --select id: exit %d %q %s", tty, line, r.code, r.stdout, r.stderr)
			}
		}
	}
}
