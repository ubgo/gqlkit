package commandspec

import (
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// Which values an argument's source reads, and whether a run with nothing
// given has them. The runner decides with the first what it can look up; the
// pages say with the second what a run needs, so both read the same names.

// SourceValues are the values an argument's source reads: the one that fills
// it, or those its lookup cannot run without.
func (l *List) SourceValues(a *Arg) []string {
	switch {
	case a.Source == nil:
		return nil
	case a.Source.Value != "":
		return []string{a.Source.Value}
	}
	b := l.Arguments[a.Source.Resolve]
	if b == nil || b.Resolve == nil {
		return nil
	}
	return append(slices.Clone(b.Resolve.Uses), l.DocumentNeeds(b.Resolve.Query)...)
}

// DocumentNeeds are the values a lookup's document cannot run without: those
// of its non-null variables with no default. One that does not parse has none
// (the generator and the lookup report it).
func (l *List) DocumentNeeds(doc string) []string {
	if !strings.Contains(doc, "$") {
		return nil // every page of a big list asks: nothing to parse for
	}
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil
	}
	var names []string
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			if l.Values[vd.Variable] != nil && vd.Type.NonNull && vd.DefaultValue == nil {
				names = append(names, vd.Variable)
			}
		}
	}
	return names
}

// lacks are the values that argument a's source needs and that neither a
// default nor, with lookups, a fallback gives: only the person or the app
// can. A fallback counts as finding something, which only a run can tell.
func (l *List) lacks(a *Arg, lookups bool) []string {
	var out []string
	seen := map[string]bool{}
	for todo := l.SourceValues(a); len(todo) > 0; todo = todo[1:] {
		name := todo[0]
		v := l.Values[name]
		if seen[name] || v != nil && v.Default != nil {
			continue
		}
		seen[name] = true
		if v != nil && v.Fallback != nil && lookups {
			todo = append(todo, l.DocumentNeeds(v.Fallback.Query)...)
			continue
		}
		out = append(out, name)
	}
	return out
}

// sourceGives reports whether argument a's source has a value with nothing
// given, by defaults alone or, with lookups, by fallbacks too.
func (l *List) sourceGives(a *Arg, lookups bool) bool {
	if a.Source == nil || a.Source.Value == "" && l.Arguments[a.Source.Resolve] == nil {
		return false
	}
	return len(l.lacks(a, lookups)) == 0
}

// objectFilled reports whether a run with nothing given sends the input
// object whole all the same: its fields are filled by defaults, or by lookups
// that leave no required field of it open (a lookup alone never makes a run
// send an object that lacks one).
func (c *CommandFacts) objectFilled(whole *Arg) bool {
	if c.alwaysSends(whole, "") {
		return true
	}
	fill := filling{c: c, complete: map[string]bool{}}
	vars := map[string]any{}
	var filled []string
	for _, f := range c.object(whole.Var).fields {
		if f.sentDefault() != nil || c.list.sourceGives(f, true) {
			filled = append(filled, f.Field)
			c.FillField(vars, f, filledIn{})
		}
	}
	fill.sent = vars[whole.Var]
	for _, path := range filled {
		if fill.sends(whole.Type, path) {
			return true
		}
	}
	return false
}

// filling is what a run with nothing given sends of an input object
// (FillField), and which of the objects in it, by path, lack nothing.
type filling struct {
	c        *CommandFacts
	sent     any
	complete map[string]bool
}

// sends reports whether every object above the field at path has all it needs.
func (f *filling) sends(typ, path string) bool {
	for path != "" {
		path = parentPath(path)
		of := typ
		if path != "" {
			in := f.c.fieldAt(typ, path)
			if in == nil {
				continue // List.Inputs does not say
			}
			of = in.Type
		}
		if !f.whole(of, path) {
			return false
		}
	}
	return true
}

// whole reports whether the object at path, of the input object type typ, has
// each field it needs, and the objects it needs theirs. A type List.Inputs
// does not hold lacks nothing that is known.
func (f *filling) whole(typ, path string) bool {
	t := f.c.list.Inputs[NamedType(typ)]
	obj, isObject := at(f.sent, path).(map[string]any)
	if t == nil || !isObject {
		return true
	}
	all, known := f.complete[path]
	if known {
		return all
	}
	all = !slices.ContainsFunc(t.Fields, func(in *InputField) bool {
		return in.Needed() && (obj[in.Name] == nil || !f.whole(in.Type, strings.TrimPrefix(path+"."+in.Name, ".")))
	})
	f.complete[path] = all
	return all
}

// valueFlag is the flag of the value called name that command c takes, ""
// for none: a flag of the command's own may have its name.
func (c *CommandFacts) valueFlag(name string) string {
	if v := c.list.Values[name]; v != nil && c.Command != nil && slices.Contains(c.Values, name) {
		return OrDefault(v.Flag, "")
	}
	return ""
}

// SharesFlag reports whether argument a, which the value called name fills,
// has the value's flag for its own: one flag then gives both. A switch says
// true or false, which is no text of the value.
func (l *List) SharesFlag(a *Arg, name string) bool {
	v := l.Values[name]
	return v != nil && a.Source != nil && a.Source.Value == name && a.Flag != "" && a.Flag == OrDefault(v.Flag, "") && !a.Secret && a.Bool == nil && a.Invert == nil
}

// SourceNeeded says when a run is refused unless the person or the app gives
// what fills argument a: "" on every run, else once the object it names is
// given (as RequiredWhen); needed is false where the run can do without it,
// or a default or a lookup gives it.
func SourceNeeded(c *CommandFacts, a *Arg) (when string, needed bool) {
	if a.Source == nil || len(c.list.lacks(a, true)) == 0 {
		return "", false
	}
	if a.Field == "" {
		return "", a.Required && a.Default == nil
	}
	return c.neededWhen(a)
}

// saidByValues reports whether the flags of the values that argument a's
// source lacks are all on c: their notes say that a run needs them.
func (c *CommandFacts) saidByValues(a *Arg) bool {
	return !slices.ContainsFunc(c.list.lacks(a, true), func(name string) bool { return c.valueFlag(name) == "" })
}

// FlagNeeded says when a run is refused without argument a's own flag or
// word, unlessApp where the app's settings may give what fills it instead:
// AlwaysNeeded and RequiredWhen, and for an argument with a source the same
// where no value's flag says it. A flag the app hides from help is not one to
// ask for.
func FlagNeeded(c *CommandFacts, a *Arg) (when string, needed, unlessApp bool) {
	switch {
	case a.Source != nil:
		when, needed = SourceNeeded(c, a)
		return when, needed && !a.HiddenFlag && !c.saidByValues(a), true
	case AlwaysNeeded(c, a):
		return "", true, a.Field == "" && a.Kind == ArgObject && len(c.fillers(a)) > 0
	}
	when = RequiredWhen(c, a)
	return when, when != "", false
}

// OpenMatch is the argument that c's confirmation asks to be typed back
// (Confirm.Match) where a run may have no value for it, nil otherwise: nothing
// requires it, and no default always gives it (a lookup may find nothing). A
// run that asks is then refused, so the pages say that the confirmation needs
// it.
func OpenMatch(c *CommandFacts) *Arg {
	if c.Command == nil {
		return nil
	}
	a := c.MatchArg()
	switch {
	case a == nil || AlwaysNeeded(c, a) || c.list.alwaysFills(a):
		return nil
	case a.Field == "":
		if a.Required || ServerDefault(c, a) != nil {
			return nil
		}
	default:
		if when, needed := c.neededWhen(a); needed && when == "" || !c.mayLack(a) {
			return nil
		}
	}
	return a
}

// matchNote says of argument a that c's confirmation needs it (OpenMatch), ""
// where it does not.
func matchNote(c *CommandFacts, a *Arg) string {
	if c.Command == nil || a != c.MatchArg() || OpenMatch(c) == nil {
		return ""
	}
	note := "needed to confirm"
	if c.Confirm.Condition() != "" {
		note = "needed when it asks to confirm"
	}
	switch {
	case a.Source == nil:
	case c.list.sourceGives(a, true):
		note += " where the lookup finds nothing"
	default:
		note += ", unless the app's settings give it"
	}
	return note
}

// fillers are the fields of an input object that a source fills once the
// person or the app gives its value.
func (c *CommandFacts) fillers(whole *Arg) []*Arg {
	var out []*Arg
	for _, f := range c.object(whole.Var).fields {
		if f.Source != nil {
			out = append(out, f)
		}
	}
	return out
}

// fillerFlags are the flags of the values that fill a field of an input
// object: "--station".
func (c *CommandFacts) fillerFlags(whole *Arg) []string {
	var out []string
	for _, f := range c.fillers(whole) {
		for _, name := range c.list.lacks(f, true) {
			if flag := c.valueFlag(name); flag != "" && !slices.Contains(out, "--"+flag) {
				out = append(out, "--"+flag)
			}
		}
	}
	return out
}
