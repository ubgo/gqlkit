package commandgen

import (
	"fmt"
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// sortedKeys are a map's keys in order.
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// lookupFits checks the queries that find a value (Fallback) or an
// argument (Resolve): Pick reads one plain value the query selects, every
// variable the query needs is a value's, and NotFound names what it Uses.
func (g *generator) lookupFits() []error {
	var errs []error
	l := g.list
	for _, name := range sortedKeys(l.Values) {
		if fb := l.Values[name].Fallback; fb != nil {
			at := fmt.Sprintf("Values[%q].Fallback.", name)
			errs = append(errs, g.pickFits(at, fb.Query, fb.Pick, true)...)
			errs = append(errs, g.lookupVariables(at, fb.Query, name, nil)...)
		}
	}
	for _, name := range sortedKeys(l.Arguments) {
		r := l.Arguments[name].Resolve
		if r == nil {
			continue
		}
		at := fmt.Sprintf("Arguments[%q].Resolve.", name)
		used, plain := false, true
		for _, c := range l.Commands {
			for _, a := range c.Args {
				if a.Source != nil && a.Source.Resolve == name {
					used = true
					plain = plain && !a.List && a.Kind != commandspec.ArgObject && a.Kind != commandspec.ArgJSON
				}
			}
		}
		if !used {
			errs = append(errs, softError{misfit(fmt.Sprintf("Arguments[%q]", name), "no argument's Source names it"), "it never runs"})
		}
		errs = append(errs, g.pickFits(at, r.Query, r.Pick, plain)...)
		errs = append(errs, g.pickedFits(at, name, r)...)
		errs = append(errs, g.lookupVariables(at, r.Query, "", r.Uses)...)
		for _, m := range commandspec.Placeholder.FindAllString(r.NotFound, -1) {
			if u := m[1 : len(m)-1]; !slices.Contains(r.Uses, u) {
				errs = append(errs, misfit(at+"NotFound", "%s is not in Uses (%s); it would print as typed", m, someNames(r.Uses)))
			}
		}
	}
	return errs
}

// pickFits checks a lookup's Pick over what its query selects; plain says
// it must give one plain value.
func (g *generator) pickFits(at, query, pick string, plain bool) []error {
	v, err := jqFits(at+"Pick", pick, g.data(query), true)
	if err == nil && plain && (v.kind == kindObject || v.kind == kindList) {
		err = &fitError{at + "Pick", pick, v.what() + ", not one plain value"}
	}
	return one(err)
}

// pickedFits checks that a lookup which finds true or false fills no
// argument of another built-in type. Text and numbers are left to the run:
// either may be read as the other.
func (g *generator) pickedFits(at, name string, r *commandspec.Resolve) []error {
	v, err := jqFits(at+"Pick", r.Pick, g.data(r.Query), true)
	if err != nil || v.kind != kindBool {
		return nil
	}
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			t := g.sentType(c, a)
			if a.Source == nil || a.Source.Resolve != name || t == nil || t.Elem != nil || !slices.Contains(builtinScalars, t.Name()) {
				continue
			}
			if t.Name() != "Boolean" {
				return one(&fitError{at + "Pick", r.Pick, fmt.Sprintf("%s, and argument %s of %s is %s", v.what(), a.Name, c.Name, t.String())})
			}
		}
	}
	return nil
}

// lookupVariables checks that a value gives each variable of a lookup's
// query. self is the value the lookup is for.
func (g *generator) lookupVariables(at, query, self string, uses []string) []error {
	op := g.operationOf(query)
	if op == nil {
		return nil
	}
	var errs []error
	for _, v := range op.VariableDefinitions {
		name := v.Variable
		needed := v.Type.NonNull && v.DefaultValue == nil
		_, value := g.list.Values[name]
		switch {
		case value && name == self && needed:
			errs = append(errs, misfit(at+"Query", "it needs $%s, the value it looks up", name))
		case value || slices.Contains(uses, name):
		case needed:
			errs = append(errs, misfit(at+"Query", "it needs $%s, which no value gives; the values are %s", name, someNames(sortedKeys(g.list.Values))))
		default:
			errs = append(errs, softError{misfit(at+"Query", "it has $%s, which no value gives", name), "it is never sent"})
		}
	}
	return errs
}

// sourcesFit notes a value that fills an argument of the command, itself
// or through a lookup, but whose flag the command does not take: only the
// app's own settings (Options.Value) can give it then.
func (g *generator) sourcesFit(c *commandspec.Command) []error {
	var errs []error
	for _, a := range c.Args {
		if a.Source == nil {
			continue
		}
		names := []string{a.Source.Value}
		if b := g.list.Arguments[a.Source.Resolve]; b != nil && b.Resolve != nil {
			names = b.Resolve.Uses
		}
		for _, name := range names {
			v := g.list.Values[name]
			if v == nil || slices.Contains(c.Values, name) || commandspec.OrDefault(v.Flag, "") == "" || v.Default != nil || v.Fallback != nil {
				continue
			}
			errs = append(errs, softError{fmt.Errorf("argument %s: the value %s that fills it is not in the command's Values, so --%s is no flag of it", a.Name, name, *v.Flag), "only the app's Options.Value can give it"})
		}
	}
	return errs
}
