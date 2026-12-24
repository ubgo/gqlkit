package commandgen

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The API gives the fields of an input object their defaults once the object is
// there. An object that the app or a page makes, and no person, brings them
// with it: `state = RUNNING` filters a list that nobody asked to filter.

// checkSwitchedOn refuses an object that a hook's setting, or a page, makes
// whose other fields have defaults that no hook decided.
func (g *generator) checkSwitchedOn(c *commandspec.Command) error {
	made := map[string]bool{} // told of already
	var errs []error
	tell := func(what, at string, fields []string, ways string) {
		if len(fields) > 0 && !made[at] {
			made[at] = true
			errs = append(errs, fmt.Errorf("%s makes the object %s where nobody gives it, and that switches on the schema's default of %s; decide each in the hook: %s", what, at, joinAnd(fields), ways))
		}
	}
	for _, a := range c.Args {
		by := g.givenBy(a)
		if by == "" || !g.alwaysSent(a) {
			continue
		}
		what := "argument " + a.Name + ": " + by
		if over := g.objectsOver(c, a); len(over) == 1 && !over[0].required {
			ways := "m.Set, m.Fill or a Default for it"
			if a.Fill != nil {
				ways += ", or m.FillWhenGiven for " + a.Name + ", which leaves out an object nobody gave"
			}
			tell(what, over[0].path, g.switchedOn(c, over[0]), ways)
		}
		if v := g.sentValue(a); v != nil && !g.required[a] {
			g.leftOutOf(g.typeOf(c, a), v, a.Name, func(at string, fields []string) {
				tell(what, at, fields, "name it in the value")
			})
		}
	}
	if c.Paging == nil {
		return errors.Join(errs...)
	}
	for _, p := range pageArgs(c.Paging) {
		a := c.Arg(p.name)
		if a == nil {
			continue
		}
		over := g.objectsOver(c, a)
		first := slices.IndexFunc(over, func(o object) bool { return !o.required })
		if first < 0 {
			continue
		}
		for _, o := range over[first:] {
			tell("Paging."+p.setting, o.path, g.switchedOn(c, o), "m.Set, m.Fill or a Default for it")
		}
	}
	return errors.Join(errs...)
}

// switchedOn are the fields of an object with a default that neither a hook nor
// the paging gives, each with it.
func (g *generator) switchedOn(c *commandspec.Command, o object) []string {
	var out []string
	for _, f := range o.def.Fields {
		path := o.path + "." + f.Name
		if !hasDefault(f) || isPaged(c, path) {
			continue
		}
		if x := g.argAt(c, path); x == nil || !g.alwaysSent(x) {
			out = append(out, path+" ("+f.DefaultValue.String()+")")
		}
	}
	return out
}

// sentValue is the value a hook wrote for an argument, nil for none.
func (g *generator) sentValue(a *commandspec.Arg) any {
	if a.Set != nil {
		return a.Set
	}
	return g.hookDefault(a)
}

// leftOutOf calls tell for each object in a value a hook wrote, with the fields
// it leaves to their defaults.
func (g *generator) leftOutOf(t *ast.Type, v any, at string, tell func(at string, fields []string)) {
	if items, isList := v.([]any); isList {
		for _, x := range items {
			g.leftOutOf(t, x, at, tell)
		}
		return
	}
	in := g.inputType(t.Name())
	o, isObject := v.(map[string]any)
	if in == nil || !isObject {
		return
	}
	var out []string
	for _, f := range in.Fields {
		if x, has := o[f.Name]; has {
			g.leftOutOf(f.Type, x, at+"."+f.Name, tell)
		} else if hasDefault(f) {
			out = append(out, at+"."+f.Name+" ("+f.DefaultValue.String()+")")
		}
	}
	tell(at, out)
}

// hasDefault is whether a field has a default that says more than null, which is
// what is left out too.
func hasDefault(f *ast.FieldDefinition) bool {
	return f.DefaultValue != nil && f.DefaultValue.Kind != ast.NullValue
}

// isPaged is whether the paging writes the field at a path, or one in it.
func isPaged(c *commandspec.Command, path string) bool {
	return c.Paging != nil && slices.ContainsFunc(pageArgs(c.Paging), func(p pagePart) bool {
		return leadsTo([]string{p.name}, path)
	})
}
