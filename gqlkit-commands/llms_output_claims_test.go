package commands

import (
	"slices"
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
		if page := e.run("", "describe", "--llms").stdout; strings.Contains(page, "per line") {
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
		if page := e.run("", "describe", "--llms").stdout; !strings.Contains(page, "in a pipe, with or without --json, one JSON item per line (NDJSON)") {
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

// TestLlmsJSONClaimsMatchRuns (class guard, I24 and I54 of blind test 7):
// what llms.txt, the generated page and describe --llms alike, says of the
// JSON a pipe gets is what every kind of run prints there: each
// Output.Pretty × Output.Unwrap × --json on and off the app × no flag,
// --json, -o json and both × one object, a page, --all and --jq.
func TestLlmsJSONClaimsMatchRuns(t *testing.T) {
	t.Parallel()
	for _, pretty := range []string{commandspec.PrettyTTY, commandspec.PrettyAlways, commandspec.PrettyNever} {
		for _, unwrap := range []bool{true, false} {
			for _, jsonOn := range []bool{true, false} {
				e := outputEnv(t, func(m *commandgen.Model) { m.Output.Pretty, m.Output.Unwrap = pretty, commandspec.Ptr(unwrap) })
				e.flags = map[string]FlagName{commandspec.FlagJSON: {Off: !jsonOn}}
				page := e.run("", "describe", "--llms").stdout
				if _, _, listed := strings.Cut(page, "## Output"); !listed {
					t.Fatal("llms.txt has no Output section")
				}
				indented := strings.Contains(page, "- Piped: JSON of the answer, indented over several lines")
				compact := strings.Contains(page, "- Piped (or --json): compact JSON of the answer.") || strings.Contains(page, "- Piped: compact JSON of the answer.")
				rooted := strings.Contains(page, "- JSON and YAML print the answer under its API field")
				if indented == compact || strings.Contains(page, "--json: on one line") != (indented && jsonOn) {
					t.Errorf("Pretty %s, --json %v: llms.txt says indented %v, compact %v:\n%s", pretty, jsonOn, indented, compact, page)
				}
				for _, cmd := range [][]string{{"item", "get", "--id", "1"}, {"item", "list"}, {"item", "list", "--all"}, {"item", "get", "--id", "1", "--jq", "."}} {
					for _, flags := range [][]string{nil, {"--json"}, {"-o", "json"}, {"-o", "json", "--json"}} {
						oneLine := slices.Contains(flags, "--json")
						if oneLine && !jsonOn {
							continue
						}
						all, jq := slices.Contains(cmd, "--all"), slices.Contains(cmd, "--jq")
						r := e.run("", append(slices.Clone(cmd), flags...)...)
						got := strings.Contains(r.stdout, "\n  ")
						if want := indented && !oneLine && !all; r.code != 0 || got != want {
							t.Errorf("Pretty %s, %q %q: indented %v, llms.txt says %v: exit %d %q", pretty, cmd, flags, got, want, r.code, r.stdout)
						}
						text := strings.Join(strings.Fields(r.stdout), "")
						under := strings.HasPrefix(text, `{"item":{`) || strings.HasPrefix(text, `{"items":{`)
						if want := rooted && !all && !jq; under != want {
							t.Errorf("Unwrap %v, %q %q: under its field %v, llms.txt says %v: %q", unwrap, cmd, flags, under, want, r.stdout)
						}
					}
				}
			}
		}
	}
}
