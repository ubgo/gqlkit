package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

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
			errs = append(errs, g.lookupFit(at, fb.Query, fb.Pick, nil, true, func(s *commandspec.ArgSource) bool { return s.Value == name })...)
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
		errs = append(errs, g.lookupFit(at, r.Query, r.Pick, r.Uses, false, func(s *commandspec.ArgSource) bool { return s.Resolve == name })...)
		reads := l.LookupReads(r.Query, r.Pick)
		for _, u := range r.Uses {
			if l.Values[u] != nil && !slices.Contains(reads, u) && !strings.Contains(r.NotFound, "{"+u+"}") {
				errs = append(errs, misfit(at+"Uses", "%s is read by nothing: Query has no variable $%s, and Pick and NotFound do not name it; what is given for it would change nothing (take it out, or use it)", u, u))
			}
		}
		for _, m := range commandspec.Placeholder.FindAllString(r.NotFound, -1) {
			if u := m[1 : len(m)-1]; !slices.Contains(r.Uses, u) {
				errs = append(errs, misfit(at+"NotFound", "%s is not in Uses (%s); it would print as typed", m, someNames(r.Uses)))
			}
		}
	}
	return errs
}

// lookupFit checks one lookup: its query reads and does nothing else
// (commandspec.LookupFault, which the runner asks too), its Pick (pickFits)
// and its variables. text and fills are pickFits's.
func (g *generator) lookupFit(at, query, pick string, uses []string, text bool, fills func(s *commandspec.ArgSource) bool) []error {
	if errs := g.oneOperation(at+"Query", query); errs != nil {
		return errs
	}
	if fault := commandspec.LookupFault(query); fault != "" {
		return one(misfit(at+"Query", "%s", fault))
	}
	return append(g.pickFits(at, query, pick, text, fills), g.lookupVariables(at, query, uses)...)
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
	builtin := slices.Contains(builtinScalars, typ)
	switch {
	case v.Kind == kindObject:
		return a.Kind == commandspec.ArgObject || l.Inputs[typ] != nil || !builtin && (a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgString)
	case len(v.Enum) > 0: // no enum value is JSON, so none fits an argument that takes it
		return slices.ContainsFunc(v.Enum, func(s string) bool { return commandspec.TextFits(l, a, s) })
	case a.Kind == commandspec.ArgObject || l.Inputs[typ] != nil:
		return v.Kind != kindBool && v.Kind != kindNumber // text may be the object's JSON
	case a.Kind == commandspec.ArgJSON:
		return !builtin || v.Kind != kindBool || typ == "Boolean"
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

// takeValues settles which values' flags a command takes: those a run of it
// may read (List.ValuesUsed), so an error that asks for --project is one the
// person can answer, and no flag is taken that nothing reads. A flag the
// command has already, for something else, stays what it is (sourcesFit says
// so) unless m.Fill or the hook chose the value. A command with Go code of its
// own keeps every value a hook named too: the code may read it.
func (g *generator) takeValues(c *commandspec.Command) {
	used := g.list.ValuesUsed(c)
	if c.Custom == nil {
		c.Values = slices.DeleteFunc(c.Values, func(name string) bool {
			v := g.list.Values[name]
			if v == nil || slices.Contains(used, name) {
				return false // ValidateList refuses one the list lacks
			}
			if flag := commandspec.OrDefault(v.Flag, ""); flag != "" {
				g.pending = append(g.pending, pendingNote{field: c.Field, text: fmt.Sprintf("its Values names %s, which no argument or lookup of it reads, so it does not take --%s", name, flag)})
			}
			return true
		})
	}
	for _, name := range used {
		flag := commandspec.OrDefault(g.list.Values[name].Flag, "")
		if flag == "" || slices.Contains(g.fills[c], name) || !g.flagTaken(c, flag) {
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
// the app's own settings (Options.Value) can give it then. It notes one that
// fills arguments with no text in common, and refuses a value
// whose flag would name a file for one argument and be the text for another.
func (g *generator) sourcesFit(c *commandspec.Command) []error {
	errs := readingsFit(g.list, c)
	facts := commandspec.FactsOf(g.list, c)
	for _, name := range c.Values {
		if commandspec.OrDefault(g.list.Values[name].Flag, "") != "" && commandspec.NothingFits(facts, name) {
			errs = append(errs, softError{fmt.Errorf("the value %s fills %s, which take no text in common", name, commandspec.FilledNames(facts, name)), "a run that takes it for them all is refused; fill one from another value"})
		}
	}
	for _, name := range g.list.ValuesUsed(c) {
		v := g.list.Values[name]
		shared := func(a *commandspec.Arg) bool { return g.list.SharesFlag(a, name) }
		if slices.Contains(c.Values, name) || v.Default != nil || v.Fallback != nil || slices.ContainsFunc(c.Args, shared) {
			continue
		}
		errs = append(errs, softError{fmt.Errorf("--%s is a flag of its own on this command, so it does not give the value %s that fills an argument; name one of the two otherwise", *v.Flag, name), "only the app's Options.Value can give it"})
	}
	return errs
}

// readingsFit refuses a value whose flag two arguments of the command read in
// two ways: a file argument always takes the name of a file.
func readingsFit(l *commandspec.List, c *commandspec.Command) []error {
	var errs []error
	for _, name := range l.ValuesUsed(c) {
		v := l.Values[name]
		shared := func(a *commandspec.Arg) bool { return l.SharesFlag(a, name) }
		if commandspec.OrDefault(v.Flag, "") == "" || !slices.Contains(c.Values, name) && !slices.ContainsFunc(c.Args, shared) {
			continue // no person types it: its text is the value itself
		}
		var file, text *commandspec.Arg
		for _, a := range c.Args {
			switch {
			case a.Source == nil || a.Source.Value != name:
			case a.File:
				file = a
			default:
				text = a
			}
		}
		if file != nil && text != nil {
			errs = append(errs, fmt.Errorf("--%s gives %s, which reads a file, and %s, which does not: one text cannot be both; set File on both or fill one from another value", *v.Flag, file.Name, text.Name))
		}
	}
	return errs
}
