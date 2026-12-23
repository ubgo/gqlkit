package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// outputSDL has a paged list and a single object.
const outputSDL = `
type Item { id: ID! name: String! }
type ItemPage { items: [Item!]! next: String }
type Query {
  item(id: ID!): Item
  items(first: Int, after: String): ItemPage!
}
`

// outputEnv is outputSDL with paging and the output settings edit sets.
func outputEnv(t *testing.T, edit func(m *commandgen.Model)) *env {
	t.Helper()
	list := genList(t, outputSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if err := m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}); err != nil {
			return err
		}
		edit(m)
		return nil
	}))
	e := newEnv(t, list)
	e.fake.on("item", `{"id":"1","name":"a"}`)
	e.fake.on("items", `{"items":[{"id":"1","name":"a"},{"id":"2","name":"b"}],"next":null}`)
	return e
}

// What llms.txt says about piped output is what a piped run prints, for
// each output setting it depends on. v0.1.2 said "every command prints
// JSON when piped" and "lists with --all are one JSON object per line"
// whatever List.Output.Default.Pipe, ListStream and a command's own
// Output.Default and Formats were.
func TestLlmsOutputClaimsMatchPipedRuns(t *testing.T) {
	t.Parallel()
	t.Run("pipe default yaml", func(t *testing.T) {
		t.Parallel()
		e := outputEnv(t, func(m *commandgen.Model) {
			m.Output.YAML = commandspec.Ptr(true)
			m.Output.Default.Pipe = commandspec.FormatYAML
		})
		r := e.run("", "item", "get", "--id", "1")
		if r.code != 0 || !strings.HasPrefix(r.stdout, "id: ") {
			t.Fatalf("a piped run does not print yaml (exit %d): %q", r.code, r.stdout)
		}
		page := e.run("", "describe", "--llms").stdout
		if strings.Contains(page, "prints JSON when piped") || !strings.Contains(page, "prints the `yaml` format when piped") {
			t.Errorf("llms.txt intro does not say piped runs print yaml:\n%s", page)
		}
		if strings.Contains(page, "- Piped (or --json): compact JSON") || !strings.Contains(page, "- Piped: the `yaml` format") {
			t.Errorf("llms.txt output section does not say piped runs print yaml:\n%s", page)
		}
	})
	t.Run("list stream off", func(t *testing.T) {
		t.Parallel()
		e := outputEnv(t, func(m *commandgen.Model) { m.Output.ListStream = commandspec.Ptr(false) })
		r := e.run("", "item", "list", "--all")
		if r.code != 0 || strings.Count(strings.TrimSpace(r.stdout), "\n") != 0 || !strings.HasPrefix(r.stdout, "[") {
			t.Fatalf("with ListStream off --all does not print one JSON array (exit %d): %q", r.code, r.stdout)
		}
		if page := e.run("", "describe", "--llms").stdout; strings.Contains(page, "one JSON object per line") {
			t.Errorf("llms.txt says --all streams one object per line with ListStream off:\n%s", page)
		}
	})
	t.Run("list stream on", func(t *testing.T) {
		t.Parallel()
		e := outputEnv(t, func(*commandgen.Model) {})
		r := e.run("", "item", "list", "--all")
		if r.code != 0 || strings.Count(strings.TrimSpace(r.stdout), "\n") != 1 {
			t.Fatalf("--all piped is not one object per line (exit %d): %q", r.code, r.stdout)
		}
		if page := e.run("", "describe", "--llms").stdout; !strings.Contains(page, "lists with --all or --limit are one JSON object per line") {
			t.Errorf("llms.txt does not say --all streams:\n%s", page)
		}
	})
	t.Run("command default and formats", func(t *testing.T) {
		t.Parallel()
		e := outputEnv(t, func(m *commandgen.Model) {
			m.Field("item").Output = &commandspec.CommandOutput{Default: commandspec.FormatTable, Formats: []string{commandspec.FormatTable, commandspec.FormatJSON}}
		})
		r := e.run("", "item", "get", "--id", "1")
		if r.code != 0 || strings.HasPrefix(r.stdout, "{") {
			t.Fatalf("item get piped does not print its own default, a table (exit %d): %q", r.code, r.stdout)
		}
		if r := e.run("", "item", "get", "--id", "1", "-o", "yaml"); r.code != commandspec.ExitUsage {
			t.Fatalf("-o yaml on a command whose formats are table and json: exit %d", r.code)
		}
		page := e.run("", "describe", "--llms").stdout
		if !strings.Contains(page, "but where a command's section names its own") {
			t.Errorf("llms.txt intro claims every command prints JSON when piped:\n%s", page)
		}
		if s := llmsSection(page, "acme", "item get"); !strings.Contains(s, "Formats: `json`, `table`; default `table`, piped too.") {
			t.Errorf("llms.txt section of item get does not name its formats and default:\n%s", s)
		}
		if s := llmsSection(page, "acme", "item list"); strings.Contains(s, "Formats:") {
			t.Errorf("llms.txt section of item list names formats it does not change:\n%s", s)
		}
	})
}
