package commandgen

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// upgradeV1 and upgradeV2 are one API before and after an upgrade that
// walks every change kind the summary reports: a command removed
// (gadgetCount), an argument renamed (widget: id is widgetId), a required
// argument added (createWidget: ownerId), an optional argument become
// required (updateWidget: name), a list become paged (widgets), a paged
// list no longer paged (things), positional words changed (pair: a b is
// b a) and a command added (gadgets).
const upgradeV1 = `
type Widget { id: ID! name: String! }
type WidgetEdge { node: Widget! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type WidgetConnection { edges: [WidgetEdge!]! pageInfo: PageInfo! }
type Query {
  widget(id: ID!): Widget
  widgets(first: Int, after: String): WidgetConnection!
  things(first: Int, after: String): WidgetConnection!
  gadgetCount: Int!
  pair(a: Int!, b: Int!): Int!
}
type Mutation {
  createWidget(name: String!): Widget
  updateWidget(id: ID!, name: String): Widget
}`

const upgradeV2 = `
type Widget { id: ID! name: String! }
type WidgetEdge { node: Widget! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type WidgetConnection { edges: [WidgetEdge!]! pageInfo: PageInfo! }
type Query {
  widget(widgetId: ID!): Widget
  widgets(first: Int, after: String): WidgetConnection!
  things(first: Int, after: String): WidgetConnection!
  gadgets: [Widget!]!
  pair(a: Int!, b: Int!): Int!
}
type Mutation {
  createWidget(name: String!, ownerId: ID!): Widget
  updateWidget(id: ID!, name: String!): Widget
}`

// upgradeHook is the app's hook in each version: v1 pages things and
// takes pair's words as a b; v2 pages widgets instead and takes them as
// b a.
func upgradeHook(v2 bool) Option {
	return Hook(func(m *Model) error {
		m.App.Name = "acme"
		paged, pos := "things", []string{"a", "b"}
		if v2 {
			paged, pos = "widgets", []string{"b", "a"}
		}
		return steps(
			m.Page(m.Field(paged), commandspec.PagingSpec{Style: commandspec.PagingRelay}),
			m.Positional(m.Field("pair"), pos...),
		)
	})
}

// generateInto writes sdl to a schema file and generates into out.
func generateInto(t *testing.T, out, sdl string, opts ...Option) *Summary {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "s.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := Generate(Config{Schema: []string{schema}, Output: out, Package: "cmdlist", Naming: Naming{Command: GroupVerb()}}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// On regeneration the summary says what changed since the previously
// generated list, read from the Go file the generator wrote last time:
// every change kind of a v1 -> v2 upgrade shows, a renamed argument as
// one removed and one added flag, both named. No previous list, and a
// regeneration that changes nothing, give no section. Blind test 4, E9:
// regenerating after an upgrade printed nothing about the removed command,
// the renamed flag or the newly required one.
func TestSummaryReportsChangesSinceThePreviousList(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "cmdlist")

	first := generateInto(t, out, upgradeV1, upgradeHook(false))
	if len(first.Changes) != 0 || strings.Contains(first.Text(), "since the previous list") {
		t.Errorf("no previous list, yet a changes section: %v\n%s", first.Changes, first.Text())
	}

	sum := generateInto(t, out, upgradeV2, upgradeHook(true))
	want := []SummaryChange{
		{Kind: ChangeCommandAdded, Command: "gadget list", Text: "gadget list: added"},
		{Kind: ChangeCommandRemoved, Command: "gadget-count get", Text: "gadget-count get: removed", Breaks: true},
		{Kind: ChangePositional, Command: "pair get", Text: "pair get: takes `B A` by position, was `A B`", Breaks: true},
		{Kind: ChangeUnpaged, Command: "thing list", Text: "thing list: no longer paged; a run sends one request; --all and --limit are gone", Breaks: true},
		{Kind: ChangeFlagAdded, Command: "widget create", Text: "widget create: --owner-id added, required", Breaks: true},
		{Kind: ChangeFlagRemoved, Command: "widget get", Text: "widget get: --id removed", Breaks: true},
		{Kind: ChangeFlagAdded, Command: "widget get", Text: "widget get: --widget-id added, required", Breaks: true},
		{Kind: ChangePaged, Command: "widget list", Text: "widget list: now paged (relay); without --all a run sends one request, --all follows every page", Breaks: true},
		{Kind: ChangeRequired, Command: "widget update", Text: "widget update: --name is now required", Breaks: true},
	}
	if !reflect.DeepEqual(sum.Changes, want) {
		t.Errorf("changes:\n%s\nwant:\n%s", changeLines(sum.Changes), changeLines(want))
	}
	text := sum.Text()
	breaks, keeps, ok := strings.Cut(text, keepsHeading+"\n")
	if !strings.Contains(breaks, changesHeading+"\n") || !ok || keeps != "  gadget list: added\n" {
		t.Errorf("the text does not keep what may break apart from the rest:\n%s", text)
	}
	for _, c := range want {
		if !strings.Contains(text, "  "+c.Text+"\n") {
			t.Errorf("the text leaves out %q:\n%s", c.Text, text)
		}
	}

	again := generateInto(t, out, upgradeV2, upgradeHook(true))
	if len(again.Changes) != 0 || strings.Contains(again.Text(), "since the previous list") {
		t.Errorf("nothing changed, yet a changes section:\n%s", again.Text())
	}
}

// A previous file the generator cannot read back (a template replaced the
// list block) gives a note saying the lists were not compared, never a
// wrong list of changes; a missing one gives nothing.
func TestSummaryChangesUnreadablePrevious(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "cmdlist")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := GeneratedHeader + "\n\npackage cmdlist\n\nimport \"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec\"\n\nfunc List() *commandspec.List { return &commandspec.List{Commands: build()} }\n"
	if err := os.WriteFile(filepath.Join(out, "commands_gen.go"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := generateInto(t, out, upgradeV2, upgradeHook(true))
	if len(sum.Changes) != 0 {
		t.Errorf("changes from an unreadable list: %v", sum.Changes)
	}
	if !slices.ContainsFunc(sum.Notes, func(n string) bool { return strings.HasPrefix(n, "changes since the previous list: not compared") }) {
		t.Errorf("no note on the unreadable list: %q", sum.Notes)
	}
}

// The reader is the inverse of the writer: every fixture's generated list
// (paging, confirmations, secrets, custom commands, defaults of every
// type) reads back to the very list written, and every example's
// committed list (Go functions in columns and confirmations too) reads
// back with its commands, so a comparison never reports a change that is
// not there.
func TestPreviousListReadsBackEveryList(t *testing.T) {
	t.Parallel()
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			t.Parallel()
			res, err := Build(Config{Schema: []string{fx.schema}, Output: t.TempDir(), Package: "cmdlist", Scalars: fx.scalars, Naming: Naming{Command: GroupVerb()}}, fx.opts...)
			if err != nil {
				t.Fatal(err)
			}
			back, err := readList(res.Files["commands_gen.go"])
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(back)
			want, _ := json.Marshal(res.Model.List)
			if !bytes.Equal(got, want) {
				t.Errorf("read back a different list:\n%s\nwrote:\n%s", got, want)
			}
			if c := listChanges(back, res.Model.List, commandspec.MountInput{}); len(c) != 0 {
				t.Errorf("read back with changes:\n%s", changeLines(c))
			}
		})
	}
	examples, _ := filepath.Glob("../../../examples/commands/*/cmdlist/*_gen.go")
	if len(examples) == 0 {
		t.Fatal("no example list found")
	}
	for _, f := range examples {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		l, err := readList(src)
		if err != nil || len(l.Commands) == 0 || l.App.Name == "" {
			t.Errorf("%s: read back %v, err %v", f, l != nil && len(l.Commands) > 0, err)
		}
		same := commandspec.MountInput{}
		if l.AppFlags != nil {
			same.Flags, same.ClashPrefix = l.AppFlags.Flags, l.AppFlags.ClashPrefix
		}
		if c := listChanges(l, l, same); len(c) != 0 {
			t.Errorf("%s: a list against itself has changes: %v", f, c)
		}
	}
}

func changeLines(cs []SummaryChange) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString("  " + c.Kind + " | " + c.Command + " | " + c.Text + "\n")
	}
	return b.String()
}
