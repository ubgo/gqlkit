package commandgen

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// fill is Fill, FillAll and FillWhenGiven on one argument.
func (g *generator) fill(c *commandspec.Command, a *commandspec.Arg, f commandspec.Fill) error {
	was := a.Fill
	switch {
	case a.Set != nil:
		return fmt.Errorf("%s %s: argument %s has both Set and %s; use one", helperOf(f), c.Name, a.Name, fillText(&f))
	case was == nil, was.All && !f.All, *was == f:
	case f.All:
		return fmt.Errorf("FillAll: argument %s of %s has both %s and %s; call FillAll first, then what differs", a.Name, c.Name, fillText(was), fillText(&f))
	default:
		return fmt.Errorf("%s %s: argument %s has both %s and %s; use one", helperOf(f), c.Name, a.Name, fillText(was), fillText(&f))
	}
	a.Fill = &f
	if was == nil {
		g.dropOwnFlag(a)
	}
	return nil
}

// dropOwnFlag takes away the flag the generator gave an argument the app
// gives. One a hook chose stays, and one it sets later is chosen too.
func (g *generator) dropOwnFlag(a *commandspec.Arg) {
	if own, generated := g.flags[a]; generated && own == a.Flag {
		a.Flag = ""
		g.flags[a] = ""
	}
}

func helperOf(f commandspec.Fill) string {
	switch {
	case f.All:
		return "FillAll"
	case f.WhenGiven:
		return "FillWhenGiven"
	}
	return "Fill"
}

// fillText names a fill as the hook wrote it: Fill("ProjectID").
func fillText(f *commandspec.Fill) string { return fmt.Sprintf("%s(%q)", helperOf(*f), f.Code) }

// object is an input object on the way to an argument that is a field: the
// path of the object from the command ("input", "input.style"), its type
// and how it is taken.
type object struct {
	path     string
	def      *ast.Definition
	required bool // non-null with no default
	defaults bool // the schema gives it a default
	list     bool
}

// objectsOver are the input objects an argument is a field of, the outer
// one first.
func (g *generator) objectsOver(c *commandspec.Command, a *commandspec.Arg) []object {
	op := g.ops[c]
	if op == nil || a.Field == "" {
		return nil
	}
	arg := op.Field.Arguments.ForName(a.Var)
	if arg == nil {
		return nil
	}
	path, typ, def := a.Var, arg.Type, arg.DefaultValue
	var out []object
	parts := strings.Split(a.Field, ".")
	for _, name := range parts {
		in := g.schema.Types[typ.Name()]
		if in == nil || in.Kind != ast.InputObject {
			break
		}
		out = append(out, object{path, in, typ.NonNull && def == nil, def != nil, typ.Elem != nil})
		f := in.Fields.ForName(name)
		if f == nil {
			break
		}
		path, typ, def = path+"."+name, f.Type, f.DefaultValue
	}
	return out
}

// checkAlwaysSent checks an argument the generated code always sends, by
// what (Fill, Set, a Default), when it is a field of an object the person
// may leave out: the object is then sent with it, which cannot work while
// the object needs something else, and would replace a default of the
// schema's for the whole object.
func (g *generator) checkAlwaysSent(c *commandspec.Command, a *commandspec.Arg, by string) error {
	other := "leave that field out of the hook"
	if a.Fill != nil {
		other = "use FillWhenGiven"
	}
	o := g.objectsOver(c, a)[0] // the only one: checkArg refuses a deeper field
	if o.required {
		return nil
	}
	if o.defaults {
		return fmt.Errorf("argument %s: %s always sends %s, which replaces the default the schema gives the whole object; %s", a.Name, by, o.path, other)
	}
	if missing := g.stillNeeded(c, o, a); missing != "" {
		return fmt.Errorf("argument %s: %s always sends the optional object %s, which also requires %s; %s", a.Name, by, o.path, missing, other)
	}
	return nil
}

// stillNeeded is a required field of an object that neither a hook nor the
// argument a gives, or "".
func (g *generator) stillNeeded(c *commandspec.Command, o object, a *commandspec.Arg) string {
	for _, f := range o.def.Fields {
		path := o.path + "." + f.Name
		if !f.Type.NonNull || f.DefaultValue != nil || a.Name == path {
			continue
		}
		if x := c.Arg(path); x != nil && g.alwaysSent(x) {
			continue
		}
		return path
	}
	return ""
}

// alwaysSent reports whether the generated code gives the argument in every
// run, whatever the person types.
func (g *generator) alwaysSent(a *commandspec.Arg) bool {
	return a.Set != nil || a.Fill != nil && (!a.Fill.WhenGiven || g.there[a]) || g.hookDefault(a) != nil
}

// hookDefault is the default a hook set, nil for the schema's own.
func (g *generator) hookDefault(a *commandspec.Arg) any { return g.sent[a] }
