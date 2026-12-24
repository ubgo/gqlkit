package commandgen

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Model is what hooks change: the command list with every field open, the Go
// package and the schema. The helpers below do the changes that need the
// schema (paging, a selection) or touch several fields at once.
//
// After the hooks the generator checks the result. Two settings that
// disagree, or one the schema cannot carry out, fail the generation with a
// message that names the command, the argument and both settings. So does an
// error of the methods below, also where the hook does not give it back, and a
// change of what the generator read from the schema (Kind, Type, Document).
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
	return nil
}

// Field returns the command generated from a root field (setVariable), or
// nil when the field has none (filtered out, removed or not a field); Edit
// turns that nil into an error. A name that is a query and a mutation fails the
// generation: Query and Mutation pick one, also when the API adds the other
// later.
func (m *Model) Field(field string) *commandspec.Command {
	c, err := m.only("Field", field)
	m.refuse(&err)
	return c
}

// only is the first command of a root field, and an error where a query and a
// mutation have the name: a setting would go to whichever comes first.
func (m *Model) only(helper, field string) (*commandspec.Command, error) {
	query, mutation := m.Query(field), m.Mutation(field)
	if query != nil && mutation != nil {
		return query, fmt.Errorf("%s: the schema has a query and a mutation %s; use m.Query(%q) or m.Mutation(%q)", helper, field, field, field)
	}
	return cmp.Or(query, mutation), nil
}

// Query is Field for a Query root field only.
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
		if c != nil && c.Field == field && c.Kind == kind {
			return c
		}
	}
	return nil
}

// Edit runs f on the command generated from a root field. A field with no
// command (renamed in the schema, filtered out) is an error that names it,
// where changing the nil Field gives would panic.
func (m *Model) Edit(field string, f func(c *commandspec.Command) error) (err error) {
	defer m.refuse(&err)
	c, err := m.known("Edit", field)
	if err != nil {
		return err
	}
	if err := f(c); err != nil {
		return fmt.Errorf("Edit %s: %w", field, err)
	}
	return nil
}

// known is the command of a root field, or an error that says why there is none
// to change.
func (m *Model) known(helper, field string) (*commandspec.Command, error) {
	c, err := m.only(helper, field)
	if c == nil {
		err = fmt.Errorf("%s: no command for the field %q (is it in the schema, and kept by the filters?)", helper, field)
	}
	return c, err
}

// Rename names the command generated from a root field ("todo page").
func (m *Model) Rename(field, name string) (err error) {
	defer m.refuse(&err)
	c, err := m.known("Rename", field)
	if err != nil {
		return err
	}
	if was, named := m.g.names[c]; named && was != name {
		return fmt.Errorf("Rename %s: it is renamed twice, to %q and to %q; use one", field, was, name)
	}
	c.Name, m.g.names[c] = name, name
	return nil
}

// Operation returns the operation a command was generated from, or nil for
// a command a hook added.
func (m *Model) Operation(c *commandspec.Command) *Operation { return m.g.ops[c] }

// Add appends a command written in Go (Custom with ModeAdd): the generated
// Code struct gets a field for its handler. m.Copy makes a second command of
// a root field.
func (m *Model) Add(c *commandspec.Command) { m.Commands = append(m.Commands, c) }

// Copy adds a second command of the root field a generated command calls,
// as it was before any hook ("variables" as "variable list" and as "variable
// export"). An argument that is secret in one of them is secret in both, and
// FillAll is for the copy too.
func (m *Model) Copy(c *commandspec.Command, name string) (made *commandspec.Command, err error) {
	defer m.refuse(&err)
	if c == nil {
		return nil, errNoCommand("Copy")
	}
	op := m.g.ops[c]
	if op == nil {
		return nil, fmt.Errorf("Copy %s: not a generated command", c.Name)
	}
	n := m.g.command(op)
	for _, all := range m.g.fillAll {
		if a, err := argOf("Copy", n, all.arg); err == nil {
			if err := m.g.fill(n, a, all.fill()); err != nil {
				return nil, err
			}
		}
	}
	m.g.copied[n] = m.g.commandSettings(n)
	for _, a := range n.Args {
		m.g.copied[a] = m.g.argSettings(a)
	}
	n.Name = name
	m.Add(n)
	return n, nil
}

// Remove takes a command out of the list.
func (m *Model) Remove(c *commandspec.Command) {
	m.Commands = slices.DeleteFunc(m.Commands, func(x *commandspec.Command) bool { return x == c })
}

// Page pages a generated query: --limit and --all follow its pages. Every
// part is named: the arguments (Limit, and Offset, Cursor or Page) and the
// fields of the answer (Items, Next...), as paths from the root field. A
// zero PagingSpec turns paging off.
func (m *Model) Page(c *commandspec.Command, p commandspec.PagingSpec) (err error) {
	defer m.refuse(&err)
	if c == nil {
		return errNoCommand("Page")
	}
	if m.g.ops[c] == nil {
		return fmt.Errorf("Page %s: not a generated command", c.Name)
	}
	m.g.beforeWriting(c)
	if p == (commandspec.PagingSpec{}) {
		c.Paging = nil
		m.g.ask(c)
		return nil
	}
	if c.Paging != nil && !reflect.DeepEqual(*c.Paging, p) {
		return fmt.Errorf("Page %s: it is paged already, in another way; use one", c.Name)
	}
	c.Paging = &p
	m.g.keepFacts(c)
	if err := m.g.checkPaging(c); err != nil {
		return inCommand(c, err)
	}
	m.g.ask(c)
	return nil
}

// Select sets the fields a generated command asks for, of one item where it
// is paged: the ones printed, and what --select replaces. "" goes back to
// the default.
func (m *Model) Select(c *commandspec.Command, selection string) (err error) {
	defer m.refuse(&err)
	if c == nil {
		return errNoCommand("Select")
	}
	if m.g.ops[c] == nil {
		return fmt.Errorf("Select %s: not a generated command", c.Name)
	}
	selection = commandspec.LineText(selection)
	if was := m.g.selects[c]; was != "" && selection != "" && was != selection {
		return fmt.Errorf("Select %s: it has another selection already; use one", c.Name)
	}
	m.g.beforeWriting(c)
	m.g.selects[c] = selection
	m.g.ask(c)
	return nil
}

// argOf is the argument a helper names: a field or an argument, or an input
// object by its own name.
func argOf(helper string, c *commandspec.Command, name string) (*commandspec.Arg, error) {
	if c == nil {
		return nil, errNoCommand(helper)
	}
	if a := c.Arg(name); a != nil {
		return a, nil
	}
	if a := c.Whole(name); a != nil {
		return a, nil
	}
	return nil, fmt.Errorf("%s %s: %s", helper, c.Name, noArg(c, name))
}

// noArg says that a command has no such argument, and which it has.
func noArg(c *commandspec.Command, name string) string {
	var names []string
	for _, a := range c.Args {
		if a != nil {
			names = append(names, a.Name)
		}
	}
	return "no argument " + name + "; the command has " + someNames(names)
}

// Fill gives an argument from the app's Go: code names a field of the
// generated Code struct, func(*commands.Ctx) (T, error). The argument has no
// flag, unless a hook sets Arg.Flag beside it: then what a person types wins
// and the function is not called. A field of an optional object is always
// sent, its object with it; FillWhenGiven leaves an object nobody gave.
func (m *Model) Fill(c *commandspec.Command, arg, code string) (err error) {
	defer m.refuse(&err)
	a, err := argOf("Fill", c, arg)
	if err != nil {
		return err
	}
	return m.g.fill(c, a, commandspec.Fill{Code: code})
}

// FillWhenGiven is Fill for a field of an optional object that is sent only
// when the person gives another part of the object.
func (m *Model) FillWhenGiven(c *commandspec.Command, arg, code string) (err error) {
	defer m.refuse(&err)
	a, err := argOf("FillWhenGiven", c, arg)
	if err != nil {
		return err
	}
	if a.Field == "" {
		return fmt.Errorf("FillWhenGiven %s: %s is not a field of an input object; use Fill", c.Name, arg)
	}
	return m.g.fill(c, a, commandspec.Fill{Code: code, WhenGiven: true})
}

// FillAll is Fill on every command that has the argument, a copy made later too.
// A command filled otherwise gets its Fill after it. The summary names the
// commands it fills and the ones it does not.
func (m *Model) FillAll(arg, code string) (err error) {
	defer m.refuse(&err)
	names, found, all := map[string]bool{}, false, fillAll{arg, code}
	for _, c := range m.Commands {
		if c == nil {
			continue
		}
		for _, a := range c.Args {
			names[a.Name] = true
		}
		if a, err := argOf("FillAll", c, arg); err == nil {
			found = true
			if err := m.g.fill(c, a, all.fill()); err != nil {
				return err
			}
		}
	}
	if !found {
		return fmt.Errorf("FillAll: no command has an argument %q; they have %s", arg, someNames(sortedKeys(names)))
	}
	if !slices.Contains(m.g.fillAll, all) {
		m.g.fillAll = append(m.g.fillAll, all)
	}
	return nil
}

// Set gives an argument a fixed value, written into the code: a plain Go
// value (text, a number, a bool, []any, map[string]any). It has no flag,
// unless a hook sets Arg.Flag beside it.
func (m *Model) Set(c *commandspec.Command, arg string, value any) (err error) {
	defer m.refuse(&err)
	a, err := argOf("Set", c, arg)
	if err != nil {
		return err
	}
	if value == nil {
		return fmt.Errorf("Set %s: %s is set to nil; leave the argument out with FilterArgs instead", c.Name, arg)
	}
	if a.Fill != nil {
		return fmt.Errorf("Set %s: argument %s has both %s and Set; use one", c.Name, a.Name, fillText(a.Fill))
	}
	if a.Set != nil && !reflect.DeepEqual(a.Set, value) {
		return fmt.Errorf("Set %s: argument %s is set already, to another value; use one", c.Name, a.Name)
	}
	a.Set = value
	m.g.dropOwnFlag(a)
	return nil
}

// Positional makes arguments words, in order. Each keeps its flag as a
// second way in (`job run abc` or `job run --id abc`, not both); set
// Arg.Flag to "" to take it away. A list that comes last takes every word
// left; "..." after its name says so, and fails for anything else.
func (m *Model) Positional(c *commandspec.Command, names ...string) (err error) {
	defer m.refuse(&err)
	if c != nil && len(c.PositionalArgs()) > 0 {
		return fmt.Errorf("Positional %s: argument %s is a word already; name every word in one call", c.Name, c.PositionalArgs()[0].Name)
	}
	for i, p := range names {
		name, variadic := strings.CutSuffix(p, "...")
		a, err := argOf("Positional", c, name)
		if err != nil {
			return err
		}
		if i == len(names)-1 && a.List {
			variadic = true
		} else if variadic {
			return fmt.Errorf("Positional %s: %q... must be a list and the last word", c.Name, name)
		}
		a.Positional, a.Variadic = i+1, variadic
	}
	return nil
}

// Document declares a document of the app's own, a query its Go sends with
// commands.Lookup or commands.Do: the generated package gets <name>Op with
// the types of its variables and its answer. It is checked against the
// schema.
func (m *Model) Document(name, text string) (err error) {
	defer m.refuse(&err)
	return m.g.addDocument(name, text)
}

// errNoCommand is a helper called with the nil m.Field or m.Command gives
// for a name that has no command: an error instead of a panic.
func errNoCommand(helper string) error {
	return fmt.Errorf("%s: no such command (m.Field or m.Command found none; m.Edit names the missing field)", helper)
}
