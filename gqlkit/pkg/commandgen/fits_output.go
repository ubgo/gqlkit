package commandgen

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"text/template/parse"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// itemsPath is the path to one field of each element of a list
// ("[.edges[].node]"), which with fieldPath a list answer does not follow:
// the rows are the list itself (the runner's output.Items).
var itemsPath = regexp.MustCompile(`^\[(\.[_A-Za-z][_0-9A-Za-z]*)+\[\](\.[_A-Za-z][_0-9A-Za-z]*)+\]$`)

// rowsAt is one row of what a table or a key-value format reads: each item
// of the list at from, or the value itself.
func rowsAt(setting, from string, printed *jqValue) (*jqValue, error) {
	at := printed
	if from != "" && (printed.kind != kindList || !fieldPath.MatchString(from) && !itemsPath.MatchString(from)) {
		var err error
		if at, err = jqFits(setting, from, printed, true); err != nil {
			return anyValue, err
		}
	}
	if at.kind == kindList {
		return at.elem, nil
	}
	return at, nil
}

// bareField is a key-value format's Key or Value that names a field
// without a dot ("owner.name").
var bareField = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*(\.[_A-Za-z][_0-9A-Za-z]*)*$`)

// columnsFit checks each column's path over a row.
func columnsFit(where string, cols []commandspec.Column, row *jqValue) []error {
	var errs []error
	for _, col := range cols {
		if col.Func == nil {
			_, err := jqFits(strings.TrimSpace(where+": column "+col.Title), col.Path, row, true)
			errs = append(errs, one(err)...)
		}
	}
	return errs
}

// formatFit checks what a format reads of the printed value. from and cols
// are the command's own, which a table format without them uses.
func formatFit(where string, f *commandspec.Format, printed *jqValue, from string, cols []commandspec.Column) []error {
	if f == nil {
		return nil
	}
	switch f.Kind {
	case commandspec.FormatTable, commandspec.FormatKeyValue:
		if f.From != "" {
			from = f.From
		}
		if f.Kind == commandspec.FormatKeyValue {
			from, cols = f.From, nil
		} else if len(f.Columns) > 0 {
			cols = f.Columns
		}
		row, err := rowsAt(where+": From", from, printed)
		if err != nil {
			return one(err)
		}
		errs := columnsFit(where, cols, row)
		for _, part := range [][2]string{{"Key", f.Key}, {"Value", f.Value}} {
			path := part[1]
			if bareField.MatchString(path) {
				path = "." + path
			} else if !strings.HasPrefix(path, ".") {
				continue
			}
			_, err := jqFits(where+": "+part[0], path, row, true)
			errs = append(errs, one(err)...)
		}
		return errs
	case commandspec.FormatLines:
		row, _ := rowsAt("", "", printed)
		_, err := jqFits(where+": Path", f.Path, row, true)
		return one(err)
	case commandspec.FormatTemplate:
		return one(templateFit(where, f.Text, printed))
	}
	return nil
}

// outputFits checks a command's columns, From and own formats against what
// its document selects: a field that is not there is an empty column, or a
// format that fails at every run.
func (g *generator) outputFits(c *commandspec.Command) []error {
	o := c.Output
	if o == nil || !sendsDocument(c) {
		return nil
	}
	printed := g.printed(c)
	var errs []error
	if row, err := rowsAt("Output.From", o.From, printed); err != nil {
		errs = append(errs, err)
	} else {
		if g.defaultColumnsKept(c) {
			// The generator chose these before a hook wrote the document or
			// turned paging off: the ones it does not answer go.
			o.Columns = slices.DeleteFunc(slices.Clone(o.Columns), func(col commandspec.Column) bool {
				return len(columnsFit("", []commandspec.Column{col}, row)) > 0
			})
			dropEmptyOutput(c)
		}
		errs = append(errs, columnsFit("Output", o.Columns, row)...)
	}
	for _, name := range slices.Sorted(maps.Keys(o.Define)) {
		errs = append(errs, formatFit("format "+name, o.Define[name], printed, o.From, o.Columns)...)
	}
	if g.answerChanges(c) {
		return softened(errs, "an after hook or the wrapper must add it")
	}
	return errs
}

// sendsDocument reports whether the runner sends the command's document
// and prints its answer: not for a command whose handler prints a value of
// its own.
func sendsDocument(c *commandspec.Command) bool {
	return c.Document != "" && (c.Custom == nil || c.Custom.Mode == commandspec.ModeWrap)
}

// answerChanges reports whether Go code of the app may change the answer
// before it prints: an after hook, or the command's wrapper.
func (g *generator) answerChanges(c *commandspec.Command) bool {
	return c.Custom != nil || hooked(g.list.Hooks.After, c)
}

// hooked reports whether a hook of refs runs on the command.
func hooked(refs []commandspec.HookRef, c *commandspec.Command) bool {
	return slices.ContainsFunc(refs, func(r commandspec.HookRef) bool { return commandspec.GlobsMatch(r.Commands, c.Name) })
}

// listFormatFits checks the formats every command may use
// (Output.Formats): one is refused when no command's answer type has what
// it reads (--select can ask for a field the default leaves out), nor the
// data object api graphql prints. A command whose handler or hook makes
// the printed value may give anything.
func (g *generator) listFormatFits() []error {
	l := g.list
	if len(l.Output.Formats) == 0 {
		return nil
	}
	var values []*jqValue
	for _, c := range l.Commands {
		if !sendsDocument(c) || g.answerChanges(c) {
			return nil
		}
		values = append(values, g.printable(c))
	}
	if commandspec.IsTrue(l.Agents.RawAPI) {
		for _, root := range []*ast.Definition{g.schema.Query, g.schema.Mutation} {
			if root != nil {
				values = append(values, g.typeFields(".", root))
			}
		}
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(l.Output.Formats)) {
		var first error
		misses := 0
		for _, v := range values {
			if found := formatFit("format "+name, l.Output.Formats[name], v, "", nil); len(found) > 0 {
				misses++
				first = cmp.Or(first, found[0])
			}
		}
		if misses == 0 || misses < len(values) {
			continue
		}
		var f *fitError
		if errors.As(first, &f) {
			errs = append(errs, fmt.Errorf("%s %s: no command's answer has it (%s)", f.setting, f.text, f.why))
		}
	}
	return errs
}

// templateFit checks the fields a template reads of the printed value.
func templateFit(where, text string, printed *jqValue) error {
	t := parse.New("format")
	t.Mode = parse.SkipFuncCheck
	if _, err := t.Parse(text, "", "", map[string]*parse.Tree{}); err != nil {
		return nil // CheckExpressions reports it
	}
	c := &templateCheck{vars: map[string]*jqValue{"$": printed}}
	c.list(t.Root, printed)
	if len(c.misses) > 0 {
		return &fitError{setting: where + ": Text", why: strings.Join(c.misses, "; ")}
	}
	return nil
}

// templateCheck reads a template over a value as jqCheck reads a jq
// expression: the fields it names must be there. What a function makes is
// not known.
type templateCheck struct {
	jqCheck
	vars map[string]*jqValue
}

// list checks the nodes of a list with "." as dot.
func (c *templateCheck) list(l *parse.ListNode, dot *jqValue) {
	if l == nil {
		return
	}
	for _, n := range l.Nodes {
		switch x := n.(type) {
		case *parse.ActionNode:
			c.pipe(x.Pipe, dot)
		case *parse.IfNode:
			c.pipe(x.Pipe, dot)
			c.list(x.List, dot)
			c.list(x.ElseList, dot)
		case *parse.WithNode:
			c.list(x.List, c.pipe(x.Pipe, dot))
			c.list(x.ElseList, dot)
		case *parse.RangeNode:
			over := c.pipe(x.Pipe, dot)
			if over == c.vars["$"] && over.kind == kindObject {
				c.miss("it ranges over the answer, which is one object, not a list")
			}
			item := c.items(over)
			for i, d := range x.Pipe.Decl {
				c.vars[d.Ident[0]] = item
				if len(x.Pipe.Decl) == 2 && i == 0 {
					c.vars[d.Ident[0]] = anyValue // the item's place
				}
			}
			c.list(x.List, item)
			c.list(x.ElseList, dot)
		case *parse.TemplateNode:
			c.pipe(x.Pipe, dot)
		}
	}
}

// pipe checks a pipeline and is its value where it is one plain read.
func (c *templateCheck) pipe(p *parse.PipeNode, dot *jqValue) *jqValue {
	if p == nil {
		return anyValue
	}
	v, plain := anyValue, len(p.Cmds) == 1 && len(p.Cmds[0].Args) == 1
	for _, cmd := range p.Cmds {
		for _, a := range cmd.Args {
			v = c.arg(a, dot)
		}
	}
	if !plain {
		v = anyValue
	}
	for _, d := range p.Decl {
		c.vars[d.Ident[0]] = v
	}
	return v
}

// arg is the value of one word of a pipeline.
func (c *templateCheck) arg(n parse.Node, dot *jqValue) *jqValue {
	fields := func(v *jqValue, names []string) *jqValue {
		for _, name := range names {
			v = c.field(v, name)
		}
		return v
	}
	switch x := n.(type) {
	case *parse.DotNode:
		return dot
	case *parse.FieldNode:
		return fields(dot, x.Ident)
	case *parse.VariableNode:
		if v := c.vars[x.Ident[0]]; v != nil {
			return fields(v, x.Ident[1:])
		}
	case *parse.PipeNode:
		return c.pipe(x, dot)
	case *parse.ChainNode:
		return fields(c.arg(x.Node, dot), x.Field)
	}
	return anyValue
}
