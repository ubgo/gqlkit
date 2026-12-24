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

// Command returns the command with the given name ("var set"), or nil. The
// name is the one the summary prints: where two commands would have one
// name, or a built-in has it, each has the name it ends with if no later
// hook changes that ("api-query"). Its Name holds what Config.Naming gave
// until the hooks are done.
func (m *Model) Command(name string) *commandspec.Command {
	name = strings.Join(strings.Fields(name), " ")
	var names map[*commandspec.Command]string
	if m.g != nil { // a Model a test of a hook made has none
		names = m.g.namesNow()
	}
	for _, c := range m.Commands {
		if strings.Join(strings.Fields(names[c]), " ") == name {
			return c
		}
	}
	return m.List.Command(name) // the name Config.Naming gave, taken
}

// Field returns the command generated from a root field (setVariable), or
// nil when the field has none (filtered out, removed or not a field); Edit
// turns that nil into an error.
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

// Query is Field for a Query root field only: where the schema has a
// query and a mutation of one name (ping), Field returns whichever comes
// first and Query and Mutation pick one.
func (m *Model) Query(field string) *commandspec.Command {
	return m.fieldOf(field, commandspec.KindQuery)
}

// Mutation is Field for a Mutation root field only.
func (m *Model) Mutation(field string) *commandspec.Command {
	return m.fieldOf(field, commandspec.KindMutation)
}

// fieldOf is the generated command of a root field of one kind.
func (m *Model) fieldOf(field, kind string) *commandspec.Command {
	for _, c := range m.Commands {
		if c.Field == field && c.Custom == nil && c.Kind == kind {
			return c
		}
	}
	return nil
}

// Edit runs f on the command generated from a root field. A field with no
// command (renamed in the schema, filtered out) is an error that names it,
// where changing the nil Field gives would panic.
func (m *Model) Edit(field string, f func(c *commandspec.Command) error) error {
	c := m.Field(field)
	if c == nil {
		return fmt.Errorf("Edit: no command for the field %q (is it in the schema, and kept by the filters?)", field)
	}
	if err := f(c); err != nil {
		return fmt.Errorf("Edit %s: %w", field, err)
	}
	return nil
}

// Rename names the command generated from a root field ("todo page").
func (m *Model) Rename(field, name string) error {
	return m.Edit(field, func(c *commandspec.Command) error { c.Name = name; return nil })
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
// that shape, has more than one list that may be the items, or the command
// more than one argument that may carry a part, in different objects of one
// depth; naming the parts (Limit, Cursor, Offset, Page, Next,
// HasNext, TotalPages, Items) states them all, and the page style needs
// them. A zero PagingSpec turns paging off. The document, the item
// selection and the default columns follow the new shape.
func (m *Model) Page(c *commandspec.Command, p commandspec.PagingSpec) error {
	if c == nil {
		return errNoCommand("Page")
	}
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
		got, err := g.overrideShape(c, f, def, sh, p)
		if err != nil {
			return err
		}
		sh = got
	default:
		got := g.shapeOf(p.Style, c, f, def)
		if got == nil {
			return fmt.Errorf("Page %s: %s does not have the %s shape (%s); name its parts (Limit, Cursor, Next, HasNext, Items)", c.Name, f.Name, p.Style, g.shapeNeeds(p.Style))
		}
		if severalArgs(got.args) != "" {
			return fmt.Errorf("Page %s: %s", c.Name, g.argsToName(op, c, *got))
		}
		if len(got.lists) > 1 {
			return m.g.severalLists(c.Name, f, p.Style, *got)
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
// replaces. A connection that is not paged also takes a selection of the
// whole answer ("nodes { id }", "totalCount"). "" goes back to the
// generated default. Where Paging.Items is jq
// that makes rows of its own ([.rows[] | {id}]), it is the whole page's
// selection.
func (m *Model) Select(c *commandspec.Command, selection string) error {
	if c == nil {
		return errNoCommand("Select")
	}
	g := m.g
	if g.ops[c] == nil {
		return fmt.Errorf("Select %s: not a generated command", c.Name)
	}
	g.selects[c] = strings.TrimSpace(selection)
	g.applyShape(c, g.shapes[c], g.selects[c])
	return nil
}

// argOrObject is the argument of that name: also an input object's
// whole-object argument where it is the object's only one (Flatten 0). An
// object whose fields are arguments of their own has several.
func argOrObject(c *commandspec.Command, name string) *commandspec.Arg {
	if a := c.Arg(name); a != nil {
		return a
	}
	whole := c.Whole(name)
	if whole != nil && slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Var == whole.Var && a.Field != "" }) {
		return nil
	}
	return whole
}

// Fill makes an argument filled by the app: it gets no flag (a secret one
// keeps --<argument>-stdin, for a value given for one run), and the
// runner asks for the named value (the app's Options.Value, then the
// value's default and fallback in List.Values). The value is added to
// List.Values (with no flag of its own) when it is not there.
//
// A flag a hook chose (Arg.Flag) stays, before Fill or after: a person's way
// to give the value for one run. A short form with no flag, or a position
// (m.Positional), is refused.
//
// Setting Arg.Source to nil afterwards takes the value away again: the
// argument has the flag of its own back.
func (m *Model) Fill(c *commandspec.Command, arg, value string) error {
	return m.fill(c, arg, value, byFill)
}

// fill is Fill, called by the helper by.
func (m *Model) fill(c *commandspec.Command, arg, value, by string) error {
	if c == nil {
		return errNoCommand("Fill")
	}
	a := argOrObject(c, arg)
	if a == nil {
		return fmt.Errorf("Fill %s: %s", c.Name, c.NoArg(arg))
	}
	if err := m.g.fillArg(c, a, value, by); err != nil {
		return err
	}
	m.g.fills[c] = append(m.g.fills[c], value) // takeValues puts it in c.Values while something reads it
	if m.Values == nil {
		m.Values = map[string]*commandspec.Value{}
	}
	if m.Values[value] == nil {
		m.Values[value] = &commandspec.Value{Flag: commandspec.Ptr("")}
	}
	return nil
}

// FillAll is Fill on every command that has the argument (a workspace id
// that every operation takes, say). An argument no command has (renamed in
// the schema) is an error that names the ones there are. A command to be
// filled otherwise gets its Fill after it.
func (m *Model) FillAll(arg, value string) error {
	names, found := map[string]bool{}, false
	for _, c := range m.Commands {
		for _, a := range c.Args {
			names[a.Name] = true
		}
		if argOrObject(c, arg) != nil {
			found = true
			if err := m.fill(c, arg, value, byFillAll); err != nil {
				return err
			}
		}
	}
	if !found {
		return fmt.Errorf("FillAll: no command has an argument %q; they have %s", arg, someNames(sortedKeys(names)))
	}
	return nil
}

// Positional makes arguments positional, in order. Each keeps its flag as
// a second way in (`run-job abc` or `run-job --id abc`, not both), unless
// the command, the runner or the app has another flag of that name
// (Arg.FlagYields); set Arg.Flag to "" to take it away. A list that comes last takes every word
// left; "..." after its name says so, and fails for anything else. A list
// before another argument takes one word, one item. An argument m.Fill fills
// takes no word; for one a hook gave a Source, the word is given instead.
func (m *Model) Positional(c *commandspec.Command, names ...string) error {
	if c == nil {
		return errNoCommand("Positional")
	}
	for i, p := range names {
		variadic := strings.HasSuffix(p, "...")
		name := strings.TrimSuffix(p, "...")
		a := argOrObject(c, name)
		if a == nil {
			return fmt.Errorf("Positional %s: %s", c.Name, c.NoArg(name))
		}
		if variadic && (i != len(names)-1 || !a.List) {
			return fmt.Errorf("Positional %s: %q... must be a list and the last positional", c.Name, name)
		}
		a.Positional, a.Variadic = i+1, variadic
	}
	return nil
}

// lastListTakesTheRest makes a list that is the last positional argument
// variadic, whether or not the hook wrote "..." (m.Positional), as its flag
// takes any number of items. A command whose own words follow
// (CustomSpec.Positional) keeps one word for it.
func lastListTakesTheRest(c *commandspec.Command) {
	words := commandspec.PositionalArgs(c)
	if len(words) == 0 || c.Custom != nil && len(c.Custom.Positional) > 0 {
		return
	}
	if last := words[len(words)-1]; last.List {
		last.Variadic = true
	}
}

// sourceText names what fills an argument: "value widget" or "resolver
// widgetId".
func sourceText(s *commandspec.ArgSource) string {
	if s.Value != "" {
		return "value " + s.Value
	}
	return "resolver " + s.Resolve
}

// errNoCommand is a helper called with the nil m.Field or m.Command gives
// for a name that has no command: an error instead of a panic.
func errNoCommand(helper string) error {
	return fmt.Errorf("%s: no such command (m.Field or m.Command found none; m.Edit names the missing field)", helper)
}
