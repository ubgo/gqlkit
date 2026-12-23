package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestHelpersNameTheArgumentsThere: every hook helper and setting that
// takes an argument's name says, for a name the command does not have
// (an argument renamed in the schema), "no argument <name>; the command
// has <its arguments>", so an upgrade sees what to name instead. A name
// that is there but cannot be used (Positional of a filled argument) says
// why. Blind test 4, E15.
func TestHelpersNameTheArgumentsThere(t *testing.T) {
	t.Parallel()
	const sdl = `type W { id: ID! name: String! }
type WidgetPage { items: [W!]! next: String }
type Query { widget(widgetId: ID!, verbose: Boolean): W widgets(first: Int, after: String): WidgetPage! }
type Mutation { deleteWidget(widgetId: ID!): Boolean! }`
	const has = "no argument id; the command has widgetId, verbose"
	const pageHas = "no argument id; the command has first, after"
	for _, tc := range []struct {
		name string
		hook func(m *Model) error
		want string
	}{
		{"Positional", on("widget", func(m *Model, c *commandspec.Command) error { return m.Positional(c, "id") }), "Positional widget get: " + has},
		{"Positional variadic", on("widget", func(m *Model, c *commandspec.Command) error { return m.Positional(c, "id...") }), "Positional widget get: " + has},
		{"Fill", on("widget", func(m *Model, c *commandspec.Command) error { return m.Fill(c, "id", "x") }), "Fill widget get: " + has},
		{"Positional of a filled argument", on("widget", func(m *Model, c *commandspec.Command) error {
			if err := m.Fill(c, "widgetId", "widget"); err != nil {
				return err
			}
			return m.Positional(c, "widgetId")
		}), "Positional widget get: argument widgetId is filled by the value widget (Fill), so it takes no flag or word"},
		{"Page Limit", on("widgets", func(m *Model, c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "id", Cursor: "after", Next: ".next", Items: ".items"})
		}), "Page widgets: " + pageHas},
		{"Page Cursor", on("widgets", func(m *Model, c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "id", Next: ".next", Items: ".items"})
		}), "Page widgets: " + pageHas},
		{"Page Offset", on("widgets", func(m *Model, c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "first", Offset: "id", Items: ".items"})
		}), "Page widgets: " + pageHas},
		{"Confirm.Match", on("deleteWidget", func(_ *Model, c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Match: "id"}
			return nil
		}), "Confirm.Match: no argument id; the command has widgetId"},
	} {
		_, err := gen(t, sdl, Hook(named), Hook(tc.hook))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// NoArg names the arguments there, capped, and says when there are none.
func TestNoArgText(t *testing.T) {
	t.Parallel()
	c := &commandspec.Command{}
	if got := c.NoArg("id"); got != "no argument id; the command has no arguments" {
		t.Errorf("no arguments: %q", got)
	}
	for i := range 15 {
		c.Args = append(c.Args, &commandspec.Arg{Name: "a" + string(rune('a'+i))})
	}
	c.Args = append(c.Args, &commandspec.Arg{Name: "input", Kind: commandspec.ArgObject})
	if got := c.NoArg("id"); !strings.HasSuffix(got, "aj and 5 more") || strings.Contains(got, "input") {
		t.Errorf("capped: %q", got)
	}
}
