package jqshape

import (
	"bytes"
	"strings"
	"text/template/parse"
)

// templateCheck reads a Go template over a value as check reads a jq
// expression: the fields it names must be there. What a function makes is
// not known.
type templateCheck struct {
	check
	vars map[string]*Value
	// why is the first thing a run cannot do, "" when it may do all.
	why string
	// wrote: a run writes something of an item, or in its place; skipped is
	// the first condition no item meets, for a field that is not there.
	wrote   bool
	skipped string
}

// TemplateMisses is why a template can never work over v, or "". Text that
// does not parse is reported by commandspec.CheckExpressions.
func TemplateMisses(text string, v *Value) string {
	return strings.Join(readTemplate(text, v).misses, "; ")
}

// TemplateReads is why a template fails or prints a field that is not
// there when it runs over v, or "". A branch taken only where a field that
// is not there has a value never runs.
func TemplateReads(text string, v *Value) string { return readTemplate(text, v).why }

// TemplateSkips is the field for whose absence a template writes nothing of
// any item of v, a list: all it writes of one stands under a condition that
// reads it. "" when it writes something of an item.
func TemplateSkips(text string, v *Value) string {
	if c := readTemplate(text, v); !c.wrote {
		return c.skipped
	}
	return ""
}

func readTemplate(text string, v *Value) *templateCheck {
	c := &templateCheck{vars: map[string]*Value{"$": v}}
	t := parse.New("format")
	t.Mode = parse.SkipFuncCheck
	if _, err := t.Parse(text, "", "", map[string]*parse.Tree{}); err == nil {
		c.list(t.Root, v, true)
	}
	return c
}

func (c *templateCheck) cannot(why string) {
	if c.why == "" {
		c.why = why
	}
}

// list checks the nodes of a list with "." as dot; runs is false in a
// branch no run takes.
func (c *templateCheck) list(l *parse.ListNode, dot *Value, runs bool) {
	if l == nil {
		return
	}
	if !runs {
		why := c.why
		defer func() { c.why = why }()
	}
	for _, n := range l.Nodes {
		switch x := n.(type) {
		case *parse.TextNode:
			// Text around the range is a heading, of no item.
			c.wrote = c.wrote || runs && dot != c.vars["$"] && len(bytes.TrimSpace(x.Text)) > 0
		case *parse.ActionNode:
			c.pipe(x.Pipe, dot, len(x.Pipe.Decl) == 0)
			_, text := x.Pipe.Cmds[0].Args[0].(*parse.StringNode)
			c.wrote = c.wrote || runs && len(x.Pipe.Decl) == 0 && !text
		case *parse.IfNode:
			is := c.pipe(x.Pipe, dot, false)
			c.branch(x.List, dot, x.Pipe, dot, !is.null())
			c.list(x.ElseList, dot, runs)
		case *parse.WithNode:
			with := c.pipe(x.Pipe, dot, false)
			c.branch(x.List, with, x.Pipe, dot, !with.null())
			c.list(x.ElseList, dot, runs)
		case *parse.RangeNode:
			c.each(x, dot)
		case *parse.TemplateNode:
			c.pipe(x.Pipe, dot, false)
		}
	}
}

// branch checks the nodes under a condition, read over at, with "." as dot.
func (c *templateCheck) branch(l *parse.ListNode, dot *Value, when *parse.PipeNode, at *Value, runs bool) {
	never := c.never(when, at)
	if c.skipped == "" {
		c.skipped = never
	}
	wrote := c.wrote
	c.list(l, dot, runs)
	c.wrote = c.wrote && (wrote || never == "")
}

// never is the field that is not there for which a condition holds of no
// value, or "": the field itself, one compared with a value, one of an "and".
func (c *templateCheck) never(p *parse.PipeNode, dot *Value) string {
	if p == nil || len(p.Cmds) != 1 {
		return ""
	}
	args := p.Cmds[0].Args
	if id, ok := args[0].(*parse.IdentifierNode); ok && (id.Ident == "and" || id.Ident == "eq") {
		args = args[1:]
	} else if len(args) > 1 {
		return ""
	}
	for _, a := range args {
		if in, ok := a.(*parse.PipeNode); ok {
			if why := c.never(in, dot); why != "" {
				return why
			}
		} else if c.arg(a, dot, false).absent != nil {
			return strings.TrimPrefix(a.String(), ".")
		}
	}
	return ""
}

// each checks a range.
func (c *templateCheck) each(x *parse.RangeNode, dot *Value) {
	over := c.pipe(x.Pipe, dot, false)
	if over == c.vars["$"] && over.Kind == Object {
		c.miss("it ranges over the answer, which is one object, not a list")
		c.cannot("it ranges over the answer, which is one object, not a list")
	}
	item := over
	switch {
	case over.null():
	case (over.Kind == Number || over.Scalar) && over != c.vars["$"]:
		c.items(over) // a range counts up to a whole number
		item = Any
	default:
		item = c.items(over)
	}
	if over.fails == nil && item.fails != nil {
		c.cannot("it ranges over " + holder(over) + ", which is " + over.kindOnly())
	}
	for i, d := range x.Pipe.Decl {
		c.vars[d.Ident[0]] = item
		if len(x.Pipe.Decl) == 2 && i == 0 {
			c.vars[d.Ident[0]] = Any // the item's place
		}
	}
	c.list(x.List, item, !over.null())
	c.list(x.ElseList, dot, true)
}

// holder names a value in what a template cannot do.
func holder(v *Value) string {
	if strings.HasPrefix(v.Name, ".") && v.Name != "." && !strings.HasPrefix(v.Name, ".[") {
		return v.Name
	}
	return "the answer"
}

// kindOnly is what a value is to a template, which tells a list from an
// object and nothing of a plain value.
func (v *Value) kindOnly() string {
	if v.Kind == List || v.Kind == Object {
		return string(v.Kind)
	}
	return "a plain value"
}

// The template functions by what they do with a value that is not there:
// takesNone make something of it, failsNone end the run. Any other prints
// what it makes of it.
var (
	takesNone = words("and or not eq ne")
	failsNone = words("lt le gt ge len index slice")
)

// shows reports whether a value that is not there spoils the output as an
// argument of the function; prints is whether the function's result is
// written out.
func shows(function parse.Node, prints bool) bool {
	id, ok := function.(*parse.IdentifierNode)
	switch {
	case ok && takesNone[id.Ident]:
		return false
	case ok && failsNone[id.Ident]:
		return true
	}
	return prints
}

// pipe checks a pipeline and is its value where it is one plain read.
// prints: what it reads is written out, so a field that is not there
// prints as "<no value>".
func (c *templateCheck) pipe(p *parse.PipeNode, dot *Value, prints bool) *Value {
	if p == nil {
		return Any
	}
	v, plain := Any, len(p.Cmds) == 1 && len(p.Cmds[0].Args) == 1
	for i, cmd := range p.Cmds {
		to := cmd.Args[0] // the function that takes the values
		if len(cmd.Args) == 1 && i+1 < len(p.Cmds) {
			to = p.Cmds[i+1].Args[0]
		}
		id, _ := cmd.Args[0].(*parse.IdentifierNode)
		runs := true
		for _, a := range cmd.Args {
			why := c.why
			v = c.arg(a, dot, shows(to, prints))
			if !runs {
				c.why = why
			}
			// and stops at a first value that is nothing, or at one that is
			// something: a later one may never be worked out.
			runs = runs && (id == nil || a == cmd.Args[0] || id.Ident != "and" && id.Ident != "or" || id.Ident == "or" && v.null())
		}
	}
	if !plain {
		v = Any
	}
	for _, d := range p.Decl {
		c.vars[d.Ident[0]] = v
	}
	return v
}

// arg is the value of one word of a pipeline.
func (c *templateCheck) arg(n parse.Node, dot *Value, prints bool) *Value {
	switch x := n.(type) {
	case *parse.DotNode:
		return dot
	case *parse.FieldNode:
		return c.fields(dot, "", x.Ident, prints)
	case *parse.VariableNode:
		if v := c.vars[x.Ident[0]]; v != nil {
			return c.fields(v, x.Ident[0], x.Ident[1:], prints)
		}
	case *parse.PipeNode:
		return c.pipe(x, dot, prints)
	case *parse.ChainNode:
		return c.fields(c.arg(x.Node, dot, prints), "(...)", x.Field, prints)
	}
	return Any
}

// fields is a chain of fields of v, written after from.
func (c *templateCheck) fields(v *Value, from string, names []string, prints bool) *Value {
	path := from
	for _, name := range names {
		path += "." + name
		next := v
		switch {
		case v.fails != nil:
		case v.null(): // a field of what is not there is not there either
		default:
			next = c.field(v, name)
			if next.fails != nil && v.Kind == List {
				c.cannot("it reads " + path + ", and " + holder(v) + " is a list (range over it: {{range " + orDot(path[:len(path)-len(name)-1]) + "}}...{{end}})")
			} else if next.fails != nil {
				c.cannot("it reads " + path + ", and " + holder(v) + " is " + v.kindOnly())
			}
		}
		v = next
	}
	if v.absent != nil && prints && len(names) > 0 {
		c.cannot("it reads " + path + ", which the answer does not have")
	}
	return v
}

func orDot(path string) string {
	if path == "" {
		return "."
	}
	return path
}
