package commandgen

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// shapes generates the synthetic all-shapes schema (testdata/shapes) as
// its fixture does.
func shapes(t *testing.T) *Result {
	t.Helper()
	res, err := Build(Config{
		Schema: []string{"testdata/shapes/schema.graphql"}, Output: t.TempDir(), Package: "cmdlist",
		Scalars: map[string]string{"Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON, "Cursor": commandspec.ArgString},
		Naming:  Naming{Command: GroupVerb()},
	}, Hook(shapesHook))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func command(t *testing.T, out *Result, name string) *commandspec.Command {
	t.Helper()
	c := out.Model.Command(name)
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
		`command old-widget list: query oldWidgets has no known verb (rename it in a hook to choose)`,
		"command widget clash: --limit (filter.limit) clashes with argument other.limit; named --filter-limit",
		"command widget clash: --limit (other.limit) clashes with argument filter.limit; named --other-limit",
		"command widget clash: --name (filter.name) clashes with argument other.name; named --filter-name",
		"command widget clash: --name (other.name) clashes with argument filter.name; named --other-name",
		"command widget list: --after (filter.after) clashes with argument after; named --filter-after",
		"command widget page: --limit is the API's argument page.limit, sent as given; the runner adds no --limit here (where it needs one, it is --cli-limit)",
		"widget create: input.parts[].label is required when input.parts is given and only --input-json gives it",
		"widget update: input.parts[].label is required when input.parts is given and only --input-json gives it",
	}
	if !slices.Equal(out.Summary.Notes, want) {
		t.Fatalf("notes:\n%s", strings.Join(out.Summary.Notes, "\n"))
	}
}

// TestEveryCommandHasASummary (regression: commands with no description in
// the schema had an empty summary): the hook's, else the schema's first
// sentence, else one built from the operation's name and kind.
func TestEveryCommandHasASummary(t *testing.T) {
	out := shapes(t)
	for _, c := range out.Model.Commands {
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
// and a recognised paging shape or connection no hook has switched on
// changes nothing but is named in the summary's hints.
func TestShapes(t *testing.T) {
	out := shapes(t)
	for _, c := range out.Model.Commands {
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
		t.Errorf("relay shape paged or tabled with no hook: %+v %+v", c.Paging, c.Output)
	}
	if !hasHint(out, HintPaging, "widget list", `widgets looks like relay paging; page it in a hook: m.Page(m.Field("widgets"), commandspec.PagingSpec{Style: "relay"})`) {
		t.Errorf("relay hint missing: %+v", out.Summary.Hints)
	}
	o, err := gen(t, `type N { id: ID! name: String } type E { node: N! cursor: String! } type C { edges: [E!]! totalCount: Int! }
		type Query { ns(offset: Int): C }`, Hook(named), Hook(func(m *Model) error { return m.Rename("ns", "n list") }))
	if err != nil {
		t.Fatal(err)
	}
	if c := command(t, o, "n list"); c.Output != nil {
		t.Fatalf("unpaged connection tabled with no hook: %+v", c.Output)
	}
	if !hasHint(o, HintTable, "n list", `ns returns a connection; table its items in a hook: c.Output = &commandspec.CommandOutput{From: "[.edges[].node]"}`) {
		t.Fatalf("table hint missing: %+v", o.Summary.Hints)
	}
}

// hasHint reports whether the summary has a hint of kind for the command
// whose text ends with text.
func hasHint(out *Result, kind, command, text string) bool {
	for _, h := range out.Summary.Hints {
		if h.Kind == kind && h.Command == command && strings.HasSuffix(h.Text, text) {
			return true
		}
	}
	return false
}

// G5: rows with no plain field (a line is two amounts) print no table: a
// terminal falls back to JSON and -o table is refused. The summary says so
// while no hook gave the command columns; rows with a plain field, a
// single object the runner tables by key, and a command with columns get
// no hint.
func TestHintRowsWithNoPlainField(t *testing.T) {
	sdl := `type Money { amount: Float! currency: String! }
		type Line { price: Money! tax: Money! }
		type Order { lines: [Line!]! total: Money! }
		type Widget { id: ID! price: Money! }
		type Fault { message: String }
		type Placed { total: Money! orderErrors: [Fault!]! }
		type Deal { total: Money! wins: [Widget!]! losses: [Widget!]! }
		type Query { lines: [Line!]! line: Line widgets: [Widget!]! order: Order deal: Deal }
		type Mutation { orderPlace: Placed }`
	o, err := gen(t, sdl, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	const refused = " with no plain field, so a terminal prints JSON and -o table is refused; "
	for name, want := range map[string]string{
		"line list":   `answers rows` + refused + `give them columns, a jq path each, in a hook: c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns(".price.amount")}`,
		"order get":   `answers one object` + refused + `table its items in a hook: c.Output = &commandspec.CommandOutput{From: ".lines", Columns: commandspec.Columns(".price.amount")}`,
		"order-place": `answers one object` + refused + `give it columns, a jq path each, in a hook: c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns(".total.amount")}`,
		"deal get":    `answers one object` + refused + `in a hook, make the one of its lists (.wins, .losses) that holds the items its rows (Output.From), with columns (Output.Columns, a jq path each) where they have no plain field`,
	} {
		if !hasHint(o, HintTable, name, want) {
			t.Errorf("%s: no table hint: %+v", name, o.Summary.Hints)
		}
	}
	for _, h := range o.Summary.Hints {
		if h.Kind == HintTable && (h.Command == "line get" || h.Command == "widget list") {
			t.Errorf("hint on %s: %s", h.Command, h.Text)
		}
	}
	o, err = gen(t, sdl, Hook(named), Hook(func(m *Model) error {
		m.Field("lines").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromPath("price.amount")}}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range o.Summary.Hints {
		if h.Kind == HintTable && h.Command == "line list" {
			t.Errorf("hint after a hook set columns: %s", h.Text)
		}
	}
}

// TestAnswerTypes: Command.Answer names every list and custom scalar of the
// document's selection, at every depth, by response key, and is nil only
// where the root field has no selection; the generated code holds it.
func TestAnswerTypes(t *testing.T) {
	t.Parallel()
	const sdl = `
scalar JSON
enum Size { S M }
interface Node { id: ID! }
type Key implements Node { id: ID! uses: [Int!] }
type Team implements Node { id: ID! size: Size sizes: [Size!]! meta: JSON metas: [JSON] grid: [[Key!]!]! keys: [Key!] }
type Query { team: Team teams: [Team!] flat: Key node: Node title: String blob: JSON cut: Team }`
	out, err := gen(t, sdl, Hook(func(m *Model) error {
		return errors.Join(
			m.Select(m.Field("team"), "id size sizes meta metas grid { id uses } keys { id }"),
			m.Select(m.Field("teams"), "id mine: keys { all: uses }"),
			m.Select(m.Field("flat"), "id"),
			m.Select(m.Field("node"), "id ... on Key { uses } ... on Team { any: meta keys { uses } }"),
			m.Select(m.Field("cut"), "id"),
		)
	}))
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{
		"team":  "sizes[] metas[] grid[][] grid.uses[] keys[] | meta metas",
		"teams": "mine[] mine.all[] | ",
		"flat":  " | ", "cut": " | ",
		"node":  "uses[] keys[] keys.uses[] | any",
		"title": "nil", "blob": "nil",
	} {
		got := "nil"
		if a := out.Model.Field(field).Answer; a != nil {
			got = strings.Join(a.Lists, " ") + " | " + strings.Join(a.Any, " ")
		}
		if got != want {
			t.Errorf("%s: %q, want %q", field, got, want)
		}
	}
}
