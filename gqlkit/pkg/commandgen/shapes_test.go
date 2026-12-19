package commandgen

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// shapes generates the synthetic all-shapes schema (testdata/shapes).
func shapes(t *testing.T) *Output {
	t.Helper()
	out, err := FromFiles(filepath.Join("testdata", "shapes", commandspec.DefaultConfigFile), []string{"testdata/shapes/schema.graphql"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func command(t *testing.T, out *Output, name string) *commandspec.Command {
	t.Helper()
	c := out.List.Command(name)
	if c == nil {
		t.Fatalf("no command %q", name)
	}
	return c
}

func flags(c *commandspec.Command) []string {
	var out []string
	for _, a := range c.Args {
		if a.Flag != "" {
			out = append(out, a.Flag)
		}
	}
	return out
}

// TestFlattenedFlagsHaveNoPrefix (regression: input-object field flags were
// --input-text, --input-user-id): fields flatten to their own names, the
// whole object keeps --<arg>-json, and only a clash keeps the prefix, with
// a note naming the clash.
func TestFlattenedFlagsHaveNoPrefix(t *testing.T) {
	out := shapes(t)
	for name, want := range map[string][]string{
		"widget create": {"name", "count", "visibility", "tags", "meta", "input-json"},
		"widget list":   {"first", "after", "name", "visibility", "tags", "filter-after", "filter-json"},
		"widget page":   {"limit", "offset", "page-json"},
		"widget clash":  {"filter-limit", "filter-name", "filter-json", "other-limit", "other-name", "other-json"},
	} {
		if got := flags(command(t, out, name)); !slices.Equal(got, want) {
			t.Errorf("%s: flags %v, want %v", name, got, want)
		}
	}
	want := []string{
		"command widget clash: --limit (filter.limit) clashes with argument other.limit; named --filter-limit",
		"command widget clash: --limit (other.limit) clashes with argument filter.limit; named --other-limit",
		"command widget clash: --name (filter.name) clashes with argument other.name; named --filter-name",
		"command widget clash: --name (other.name) clashes with argument filter.name; named --other-name",
		"command widget list: --after (filter.after) clashes with argument after; named --filter-after",
		"command widget page: --limit is the API's argument page.limit, sent as given; the runner adds no --limit here (where it needs one, it is --cli-limit)",
	}
	if !slices.Equal(out.Notes, want) {
		t.Fatalf("notes:\n%s", strings.Join(out.Notes, "\n"))
	}
	// flags.inputObjects.prefix "arg" keeps the old names.
	o, err := gen(t, `input I { text: String! } type T { id: ID! } type Query { t: T } type Mutation { createT(input: I!): T }`,
		`{"app":{"name":"x"},"flags":{"inputObjects":{"prefix":"arg"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := flags(command(t, o, "t create")); !slices.Equal(got, []string{"input-text", "input-json"}) || len(o.Notes) != 0 {
		t.Fatalf("prefix arg: %v %v", got, o.Notes)
	}
}

// TestEveryCommandHasASummary (regression: commands with no description in
// the schema had an empty summary): the config's, else the schema's first
// sentence, else one built from the operation's name and kind.
func TestEveryCommandHasASummary(t *testing.T) {
	out := shapes(t)
	for _, c := range out.List.Commands {
		if c.Summary == "" {
			t.Errorf("%s has no summary", c.Name)
		}
	}
	for name, want := range map[string]string{
		"widget create":      "Create a widget",
		"widget delete":      "Delete a widget",
		"widget archive-all": "Archive all widgets",
		"owner set-token":    "Set an owner token",
		"gadget list":        "List gadgets",
		"widget page":        "List widgets by offset",
		"widget clash":       "List clash results",
		"node get":           "Get a node",
		"viewer":             "Show the viewer",
		"server-time":        "Run the server time query",
		"ping":               "Run the ping mutation",
		"widget get":         "One widget by id; null when there is none.",
		"old-widget list":    "List old widgets (deprecated: Use widgets)",
	} {
		if got := command(t, out, name).Summary; got != want {
			t.Errorf("%s: summary %q, want %q", name, got, want)
		}
	}
	for w, want := range map[string]string{"item": "an", "user": "a", "update": "an", "order": "an", "url": "a", "gadget": "a"} {
		if got := article(w); got != want {
			t.Errorf("article(%s) = %s", w, got)
		}
	}
}

// TestShapes pins what each GraphQL shape becomes beyond the goldens:
// deprecated fields leave default selections, unions and interfaces select
// __typename with a fragment per type, a cursor override wraps the items,
// and a recognised paging shape or connection the config has not switched
// on changes nothing but is named in the summary's hints.
func TestShapes(t *testing.T) {
	out := shapes(t)
	for _, c := range out.List.Commands {
		if strings.Contains(c.Document, "sizeIn") {
			t.Errorf("%s selects the deprecated sizeIn: %s", c.Name, c.Document)
		}
	}
	if d := command(t, out, "thing list").Document; !strings.Contains(d, "__typename ... on Widget {") || !strings.Contains(d, "... on Gadget {") {
		t.Errorf("union: %s", d)
	}
	if d := command(t, out, "gadget pages").Document; !strings.Contains(d, "gadgetPage(limit: $limit, cursor: $cursor) { items { id name battery } nextCursor }") {
		t.Errorf("cursor override: %s", d)
	}
	if c := command(t, out, "widget list"); c.Paging != nil || c.Output != nil {
		t.Errorf("relay shape paged or tabled with no config: %+v %+v", c.Paging, c.Output)
	}
	if !hasHint(out, HintPaging, "widget list", `widgets looks like relay paging; add "commands": { "widgets": { "paging": { "style": "relay" } } } to page it`) {
		t.Errorf("relay hint missing: %+v", out.Summary.Hints)
	}
	o, err := gen(t, `type N { id: ID! name: String } type E { node: N! cursor: String! } type C { edges: [E!]! totalCount: Int! }
		type Query { ns(offset: Int): C }`, `{"app":{"name":"x"},"commands":{"ns":{"name":"n list"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if c := command(t, o, "n list"); c.Output != nil {
		t.Fatalf("unpaged connection tabled with no config: %+v", c.Output)
	}
	if !hasHint(o, HintTable, "n list", `ns returns a connection; add "commands": { "ns": { "output": { "from": "[.edges[].node]" } } } to table its items`) {
		t.Fatalf("table hint missing: %+v", o.Summary.Hints)
	}
}

// hasHint reports whether the summary has a hint of kind for the command
// whose text ends with text.
func hasHint(out *Output, kind, command, text string) bool {
	for _, h := range out.Summary.Hints {
		if h.Kind == kind && h.Command == command && strings.HasSuffix(h.Text, text) {
			return true
		}
	}
	return false
}
