package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Model is what hooks change and templates render: the command list (every
// list-wide setting and every command, all fields open), the Go package and
// the schema. A hook may change any field, add commands to Commands or
// remove them; the helpers below do the changes that need the schema
// (paging, a selection) or touch several fields at once.
//
// After the hooks the generator checks the result: names and flags unique,
// documents valid against the schema, the closed sets of the list
// (commandspec.ValidateList). A problem fails Generate, naming the command.
type Model struct {
	*commandspec.List
	// Package is the Go package name of the generated code.
	Package string
	// Schema is the parsed schema.
	Schema *ast.Schema

	g *generator
}

// Command returns the command with the given name ("var set"), or nil.
func (m *Model) Command(name string) *commandspec.Command {
	return m.List.Command(strings.Join(strings.Fields(name), " "))
}

// Field returns the command generated from a root field (setVariable), or
// nil when the field has none (filtered out, removed or not a field).
func (m *Model) Field(field string) *commandspec.Command {
	for _, c := range m.Commands {
		if c.Field == field && c.Custom == nil {
			return c
		}
	}
	for _, c := range m.Commands {
		if c.Field == field {
			return c
		}
	}
	return nil
}

// Operation returns the operation a command was generated from, or nil for
// a command a hook added.
func (m *Model) Operation(c *commandspec.Command) *Operation { return m.g.ops[c] }

// Add appends a command (a custom one: Kind commandspec.KindCustom and a
// Custom spec, run by the app's handler).
func (m *Model) Add(c *commandspec.Command) { m.Commands = append(m.Commands, c) }

// Remove takes a command out of the list.
func (m *Model) Remove(c *commandspec.Command) {
	m.Commands = slices.DeleteFunc(m.Commands, func(x *commandspec.Command) bool { return x == c })
}

// Page pages a generated command: --limit and --all follow its pages. A
// style alone (relay, cursor, offset; Max allowed) finds the parts by the
// style's names in List.Paging and fails when the answer does not have
// that shape; naming the parts (Limit, Cursor, Offset, Page, Next,
// HasNext, TotalPages, Items) states them all, and the page style needs
// them. A zero PagingOverride turns paging off. The document, the item
// selection and the default columns follow the new shape.
func (m *Model) Page(c *commandspec.Command, p commandspec.PagingOverride) error {
	g := m.g
	op := g.ops[c]
	if op == nil {
		return fmt.Errorf("Page %s: not a generated command", c.Name)
	}
	f := op.Field
	def := g.schema.Types[f.Type.Name()]
	sh := g.plainShape(f)
	switch {
	case p.Style == "":
	case !slices.Contains(commandspec.PagingStyleValues, p.Style):
		return fmt.Errorf("Page %s: style %q is not one of %s", c.Name, p.Style, strings.Join(commandspec.PagingStyleValues, ", "))
	case p.NamesParts() || p.Style == commandspec.PagingPage:
		got, err := g.overrideShape(c, f, def, sh, &p)
		if err != nil {
			return err
		}
		sh = got
	default:
		got := g.shapeOf(p.Style, c, f, def)
		if got == nil {
			return fmt.Errorf("Page %s: %s does not have the %s shape (%s); name its parts (Limit, Cursor, Next, HasNext, Items)", c.Name, f.Name, p.Style, g.shapeNeeds(p.Style))
		}
		got.paging.Max = p.Max
		sh = *got
	}
	g.applyShape(c, sh, g.selects[c])
	return nil
}

// Select sets a generated command's item selection (for a paged or
// connection answer, the selection of one item; the page's own fields are
// kept around it): the fields printed by default, and what --select
// replaces. "" goes back to the generated default.
func (m *Model) Select(c *commandspec.Command, selection string) error {
	g := m.g
	if g.ops[c] == nil {
		return fmt.Errorf("Select %s: not a generated command", c.Name)
	}
	g.selects[c] = strings.TrimSpace(selection)
	g.applyShape(c, g.shapes[c], g.selects[c])
	return nil
}

// Fill makes an argument filled by the app: it gets no flag, and the
// runner asks for the named value (the app's Options.Value, then the
// value's default and fallback in List.Values). The value is added to
// List.Values (with no flag of its own) when it is not there.
func (m *Model) Fill(c *commandspec.Command, arg, value string) error {
	a := c.Arg(arg)
	if a == nil {
		return fmt.Errorf("Fill %s: no argument %q", c.Name, arg)
	}
	a.Source = &commandspec.ArgSource{Value: value}
	a.Flag, a.Short, a.Positional, a.Variadic, a.HiddenFlag = "", "", 0, false, false
	c.Values = append(c.Values, value)
	if m.Values == nil {
		m.Values = map[string]*commandspec.Value{}
	}
	if m.Values[value] == nil {
		m.Values[value] = &commandspec.Value{Flag: commandspec.Ptr("")}
	}
	return nil
}

// FillAll is Fill on every command that has the argument (a workspace id
// that every operation takes, say).
func (m *Model) FillAll(arg, value string) error {
	for _, c := range m.Commands {
		if c.Arg(arg) != nil {
			if err := m.Fill(c, arg, value); err != nil {
				return err
			}
		}
	}
	return nil
}

// Positional makes arguments positional, in order: they take no flag. A
// name ending in "..." is a variadic list and must be last.
func (m *Model) Positional(c *commandspec.Command, names ...string) error {
	for i, p := range names {
		variadic := strings.HasSuffix(p, "...")
		name := strings.TrimSuffix(p, "...")
		a := c.Arg(name)
		if a == nil || a.Source != nil {
			return fmt.Errorf("Positional %s: %q is not an argument that takes a flag", c.Name, name)
		}
		if variadic && (i != len(names)-1 || !a.List) {
			return fmt.Errorf("Positional %s: %q... must be a list and the last positional", c.Name, name)
		}
		a.Positional, a.Variadic = i+1, variadic
		a.Flag, a.Short = "", ""
	}
	return nil
}
