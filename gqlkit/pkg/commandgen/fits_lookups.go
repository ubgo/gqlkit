package commandgen

import (
	"fmt"
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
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
			errs = append(errs, g.lookupVariables(at, fb.Query, nil)...)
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
		errs = append(errs, g.lookupVariables(at, r.Query, r.Uses)...)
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
	if err == nil && plain && (v.Kind == kindObject || v.Kind == kindList) {
		err = &fitError{at + "Pick", pick, v.What() + ", not one plain value"}
	}
	return one(err)
}

// pickedFits checks that a lookup which finds true or false fills no
// argument of another built-in type. Text and numbers are left to the run:
// either may be read as the other.
func (g *generator) pickedFits(at, name string, r *commandspec.Resolve) []error {
	v, err := jqFits(at+"Pick", r.Pick, g.data(r.Query), true)
	if err != nil || v.Kind != kindBool {
		return nil
	}
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			t := g.sentType(c, a)
			if a.Source == nil || a.Source.Resolve != name || t == nil || t.Elem != nil || !slices.Contains(builtinScalars, t.Name()) {
				continue
			}
			if t.Name() != "Boolean" {
				return one(&fitError{at + "Pick", r.Pick, fmt.Sprintf("%s, and argument %s of %s is %s", v.What(), a.Name, c.Name, t.String())})
			}
		}
	}
	return nil
}

// lookupVariables checks that a value gives each variable of a lookup's
// query. self is the value the lookup is for.
func (g *generator) lookupVariables(at, query string, uses []string) []error {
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
		case value || slices.Contains(uses, name):
		case needed:
			errs = append(errs, misfit(at+"Query", "it needs $%s, which no value gives; the values are %s", name, someNames(sortedKeys(g.list.Values))))
		default:
			errs = append(errs, softError{misfit(at+"Query", "it has $%s, which no value gives", name), "it is never sent"})
		}
	}
	return errs
}

// valuesUsed are the values that fill the command's arguments: named by
// their Source, read by their lookups, and read by the fallbacks of those.
func (g *generator) valuesUsed(c *commandspec.Command) []string {
	var used []string
	var add func(names ...string)
	add = func(names ...string) {
		for _, name := range names {
			v := g.list.Values[name]
			if v == nil || slices.Contains(used, name) {
				continue
			}
			used = append(used, name)
			if v.Fallback != nil {
				add(documentVariables(v.Fallback.Query)...)
			}
		}
	}
	for _, a := range c.Args {
		if a.Source == nil {
			continue
		}
		add(a.Source.Value)
		if b := g.list.Arguments[a.Source.Resolve]; b != nil && b.Resolve != nil {
			add(b.Resolve.Uses...)
			add(documentVariables(b.Resolve.Query)...)
		}
	}
	return used
}

// documentVariables are the variables a lookup's document declares, none
// for one that does not parse (validateDocuments says so).
func documentVariables(doc string) []string {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil
	}
	var names []string
	for _, op := range q.Operations {
		for _, v := range op.VariableDefinitions {
			names = append(names, v.Variable)
		}
	}
	return names
}

// takeValues adds the values that fill a command's arguments to its Values,
// so it takes their flags: an error that asks for --project is one the
// person can answer. A flag the command has already, for something else,
// stays what it is (sourcesFit says so).
func (g *generator) takeValues(c *commandspec.Command) {
	for _, name := range g.valuesUsed(c) {
		if flag := commandspec.OrDefault(g.list.Values[name].Flag, ""); flag == "" || !g.flagTaken(c, flag) {
			c.Values = append(c.Values, name)
		}
	}
}

// flagTaken reports whether a command has the flag for something other than
// a value. A HiddenFlag of an argument a lookup fills gives way (hookFlags).
func (g *generator) flagTaken(c *commandspec.Command, flag string) bool {
	if c.Custom != nil && c.Custom.Flags[flag] != nil {
		return true
	}
	return slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool {
		return a.Flag != "" && (a.Flag == flag && (!a.HiddenFlag || a.Source == nil) || a.Secret && a.Flag+"-stdin" == flag)
	})
}

// sourcesFit notes a value that fills an argument of the command, itself
// or through a lookup, but whose flag is another one of the command: only
// the app's own settings (Options.Value) can give it then.
func (g *generator) sourcesFit(c *commandspec.Command) []error {
	var errs []error
	for _, name := range g.valuesUsed(c) {
		v := g.list.Values[name]
		if slices.Contains(c.Values, name) || v.Default != nil || v.Fallback != nil {
			continue
		}
		errs = append(errs, softError{fmt.Errorf("--%s is a flag of its own on this command, so it does not give the value %s that fills an argument; name one of the two otherwise", *v.Flag, name), "only the app's Options.Value can give it"})
	}
	return errs
}
