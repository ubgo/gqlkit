package commandgen

import (
	"fmt"
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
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
			errs = append(errs, g.pickFits(at, fb.Query, fb.Pick, true, func(s *commandspec.ArgSource) bool { return s.Value == name })...)
			errs = append(errs, g.lookupVariables(at, fb.Query, nil)...)
		}
	}
	for _, name := range sortedKeys(l.Arguments) {
		r := l.Arguments[name].Resolve
		if r == nil {
			continue
		}
		at := fmt.Sprintf("Arguments[%q].Resolve.", name)
		used := false
		for _, c := range l.Commands {
			for _, a := range c.Args {
				if a.Source != nil && a.Source.Resolve == name {
					used = true
				}
			}
		}
		if !used {
			errs = append(errs, softError{misfit(fmt.Sprintf("Arguments[%q]", name), "no argument's Source names it"), "it never runs"})
		}
		errs = append(errs, g.pickFits(at, r.Query, r.Pick, false, func(s *commandspec.ArgSource) bool { return s.Resolve == name })...)
		errs = append(errs, g.lookupVariables(at, r.Query, r.Uses)...)
		for _, m := range commandspec.Placeholder.FindAllString(r.NotFound, -1) {
			if u := m[1 : len(m)-1]; !slices.Contains(r.Uses, u) {
				errs = append(errs, misfit(at+"NotFound", "%s is not in Uses (%s); it would print as typed", m, someNames(r.Uses)))
			}
		}
	}
	return errs
}

// pickFits checks a query's Pick over what the query selects, and that
// what it finds can fill each argument it is for (fills), as the run reads
// it: a text or a number that only some answers make fit is left to the
// run, which refuses the rest. A value's fallback (text) gives one plain
// value, read as text.
func (g *generator) pickFits(at, query, pick string, text bool, fills func(s *commandspec.ArgSource) bool) []error {
	v, err := jqFits(at+"Pick", pick, g.data(query), true)
	if err != nil {
		return one(err)
	}
	fits, whole, levels := dataFits, v, 0
	if text {
		fits = textFits
		if v.Kind == kindObject || v.Kind == kindList {
			return one(&fitError{at + "Pick", pick, v.What() + ", not one plain value"})
		}
	}
	for v != nil && v.Kind == kindList {
		v, levels = v.Elem, levels+1
	}
	known := v != nil && (v.Kind != kindAny || v.Scalar)
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			t := g.sentType(c, a)
			if a.Source == nil || !fills(a.Source) || t == nil {
				continue
			}
			// A custom scalar read as no kind of its own may hold any list.
			custom := g.namedValue("", ast.NamedType(t.Name(), nil), nil) == anyValue && (a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgString)
			if levels > len(listLevels(t))/2 && !custom || known && !fits(g.list, a, t.Name(), v) {
				return one(&fitError{at + "Pick", pick, fmt.Sprintf("%s, and argument %s of %s is %s", whole.What(), a.Name, c.Name, t.String())})
			}
		}
	}
	return nil
}

// textFits reports whether some answer of v's type fits argument a as text:
// a value's fallback gives text, read as the argument's flag would be.
func textFits(l *commandspec.List, a *commandspec.Arg, _ string, v *jqValue) bool {
	reads := func(text string) bool { return commandspec.TextFits(l, a, text) }
	switch {
	case len(v.Enum) > 0:
		return slices.ContainsFunc(v.Enum, reads)
	case v.Kind == kindBool:
		return reads("true") || reads("false")
	case v.Kind == kindNumber:
		return reads("1") || reads("0") || slices.ContainsFunc(a.Choices, func(s string) bool { _, ok := commandspec.ReadWord(commandspec.ArgFloat, s); return ok })
	}
	return true
}

// dataFits is textFits for a list lookup, whose value is read as a Ctx.Call
// variable is: a text as its flag's, true or false only as a Boolean, and a
// number not as a time, a Boolean or an enum.
func dataFits(l *commandspec.List, a *commandspec.Arg, typ string, v *jqValue) bool {
	b := *a
	b.Bool, b.Invert = nil, nil
	builtin := slices.Contains(builtinScalars, typ)
	switch {
	case v.Kind == kindObject:
		return a.Kind == commandspec.ArgObject || l.Inputs[typ] != nil || !builtin && (a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgString)
	case a.Kind == commandspec.ArgObject || l.Inputs[typ] != nil:
		return false // v is one plain value
	case a.Kind == commandspec.ArgJSON:
		return !builtin || v.Kind != kindBool || typ == "Boolean"
	case len(v.Enum) > 0:
		return slices.ContainsFunc(v.Enum, func(s string) bool { return commandspec.TextFits(l, &b, s) })
	case v.Kind == kindBool:
		return a.Kind == commandspec.ArgBool || a.Kind == commandspec.ArgString && !builtin
	case v.Kind == kindNumber:
		return a.Kind == commandspec.ArgInt || a.Kind == commandspec.ArgFloat || a.Kind == commandspec.ArgString
	}
	return true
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
