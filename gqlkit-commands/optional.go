package commands

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// A named value or a lookup fills an argument alike whether the schema needs
// it or not. What a nullable one adds is that it may stay unset: where
// nothing gives a value its source reads, it is left out. That is decided
// here, before the first lookup, as is what may not be left out without a
// word: a value's flag the person typed is used, or the run is refused.

// planLookups decides, once the command line and the app have given what
// they have, which of the arguments still open are looked up; the others are
// left out (g.left). It refuses a flag the person typed that nothing would
// read, and checks what the lookups need (lookupReady).
func (sc *valueScope) planLookups(g *gathered, c *commandspec.Command, args []*commandspec.Arg) error {
	type short struct {
		a       *commandspec.Arg
		missing string
	}
	var open []*commandspec.Arg
	var lacking []short
	for _, a := range args {
		missing, err := "", error(nil)
		if !a.Required {
			if missing, err = sc.sourceLacks(a, false); err != nil {
				return err
			}
		}
		if missing == "" {
			open = append(open, a)
			continue
		}
		g.left[a] = true
		lacking = append(lacking, short{a, missing})
	}
	open, err := sc.startObjects(g, c, open)
	if err != nil {
		return err
	}
	if err := sc.refuseTwice(g, c, open); err != nil {
		return err
	}
	if err := sc.refuseSplit(g, c, open); err != nil {
		return err
	}
	read := sc.valuesRead(g, open)
	for _, s := range lacking {
		if sc.typedUnread(s.a, read) != "" {
			_, err := sc.forArg(s.a).value(s.missing, true) // says what is not set, and what gives it
			return sc.orItself(g, c, s.a, err)
		}
	}
	for _, a := range open {
		if err := sc.lookupReady(a); err != nil {
			return sc.orItself(g, c, a, err)
		}
	}
	return nil
}

// lookedUpEmpty reports whether optional argument a stays unset because a
// fallback its lookup reads found nothing, which only the API's answer tells.
// With a flag the person typed for that lookup it is an error.
func (sc *valueScope) lookedUpEmpty(g *gathered, a *commandspec.Arg) (bool, error) {
	if a.Required || a.Source == nil || a.Source.Resolve == "" {
		return false, nil
	}
	missing, err := sc.sourceLacks(a, true)
	if err != nil || missing == "" {
		return false, err
	}
	if sc.typedUnread(a, sc.valuesRead(g, nil)) != "" {
		_, err = sc.value(missing, true)
	}
	return true, err
}

// sourceLacks is the first value that a's source cannot do without and that
// nothing gives, "" when there is none. A fallback counts as giving one
// until ask runs it.
func (sc *valueScope) sourceLacks(a *commandspec.Arg, ask bool) (string, error) {
	seen := map[string]bool{}
	sc = sc.forArg(a)
	for _, name := range sc.sourceValues(a) {
		if missing, err := sc.valueLacks(name, ask, seen); err != nil || missing != "" {
			return missing, err
		}
	}
	return "", nil
}

// valueLacks is sourceLacks of one value: its own name, or that of a value
// its fallback's document needs.
func (sc *valueScope) valueLacks(name string, ask bool, seen map[string]bool) (string, error) {
	if seen[name] {
		return "", nil // checked, or a circle its lookup reports
	}
	seen[name] = true
	rv, _, err := sc.findValue(name, false)
	if err != nil || rv.set {
		return "", err
	}
	fb := sc.list.Values[name].Fallback
	if _, null := sc.given[name]; null || fb == nil {
		return name, nil
	}
	for _, n := range sc.documentNeeds(fb.Query) {
		if missing, err := sc.valueLacks(n, ask, seen); err != nil || missing != "" {
			return missing, err
		}
	}
	if ask {
		if rv, _, err = sc.findValue(name, true); err != nil || !rv.set {
			return name, err
		}
	}
	return "", nil
}

// sourceValues are the values an argument's source reads: the one that fills
// it, or those its lookup cannot run without.
func (inv *invocation) sourceValues(a *commandspec.Arg) []string {
	switch {
	case a.Source == nil:
		return nil
	case a.Source.Value != "":
		return []string{a.Source.Value}
	}
	b := inv.list.Arguments[a.Source.Resolve]
	if b == nil || b.Resolve == nil {
		return nil
	}
	return append(slices.Clone(b.Resolve.Uses), inv.documentNeeds(b.Resolve.Query)...)
}

// documentNeeds are the values a lookup's document cannot run without.
func (inv *invocation) documentNeeds(doc string) []string {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil // docVars reports it
	}
	var names []string
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			if inv.list.Values[vd.Variable] != nil && needed(vd) {
				names = append(names, vd.Variable)
			}
		}
	}
	return names
}

// startObjects leaves out, of the arguments to look up, a field of an
// optional input object that the run does not send otherwise, where the
// object would lack a required field: nobody gave that object, and a
// fallback does not make the run need more. One whose value is at hand
// starts the object, as a default does, and what is missing is refused.
func (sc *valueScope) startObjects(g *gathered, c *commandspec.Command, open []*commandspec.Arg) ([]*commandspec.Arg, error) {
	known := withAwaited(g.vars, open)
	var waiting []*commandspec.Arg // the fields that would start an object
	for _, a := range open {
		if a.Required || a.Field == "" || parentSent(known, a) {
			continue
		}
		byAPI, err := sc.waitsForAPI(a)
		if err != nil {
			return nil, err
		}
		if byAPI {
			waiting = append(waiting, a)
		} else {
			setVar(known, a, awaited{})
		}
	}
	with := func(args []*commandspec.Arg) (map[string]any, error) {
		vars := output.Clone(known).(map[string]any)
		for _, a := range args {
			setVar(vars, a, awaited{})
		}
		return vars, sc.admitGathered(g, c, vars)
	}
	// All of them, since two may need each other; else object by object, the
	// rest again after each that fits.
	for len(waiting) > 0 {
		if _, err := with(waiting); err == nil {
			return open, nil
		}
		fits := func(a *commandspec.Arg) bool {
			siblings := slices.DeleteFunc(slices.Clone(waiting), func(o *commandspec.Arg) bool { return objectOf(o) != objectOf(a) })
			vars, err := with(siblings)
			if err == nil {
				known = vars
			}
			return err == nil
		}
		i := slices.IndexFunc(waiting, fits)
		if i < 0 {
			break
		}
		at := objectOf(waiting[i])
		waiting = slices.DeleteFunc(waiting, func(o *commandspec.Arg) bool { return objectOf(o) == at })
	}
	if _, err := with(nil); err != nil {
		return nil, err
	}
	for _, a := range waiting {
		g.left[a] = true
	}
	return slices.DeleteFunc(open, func(a *commandspec.Arg) bool { return g.left[a] }), nil
}

// objectOf is the path of the input object a field argument belongs to.
func objectOf(a *commandspec.Arg) string {
	return a.Var + "." + a.Field[:max(strings.LastIndex(a.Field, "."), 0)]
}

// waitsForAPI reports whether a's source reads a value that only a fallback
// can give, with no flag of the person's in it.
func (sc *valueScope) waitsForAPI(a *commandspec.Arg) (bool, error) {
	if sc.typedUnread(a, nil) != "" {
		return false, nil
	}
	sc = sc.forArg(a)
	for _, name := range sc.sourceValues(a) {
		if rv, _, err := sc.findValue(name, false); err != nil || !rv.set {
			return true, err
		}
	}
	return false, nil
}

// valuesRead are the values that filled an argument or that the lookups of
// open read; one the call gives itself is not read.
func (sc *valueScope) valuesRead(g *gathered, open []*commandspec.Arg) map[string]bool {
	read := map[string]bool{}
	for a := range g.sourced {
		if a.Source.Value != "" {
			read[a.Source.Value] = true
		}
	}
	for _, a := range open {
		for _, name := range sc.sourceValues(a) {
			if _, given := sc.given[name]; !given || a.Source.Value != "" {
				read[name] = true
			}
		}
	}
	return read
}

// typedUnread is a value of a's source whose flag the person typed and that
// is not in read, "" when there is none.
func (sc *valueScope) typedUnread(a *commandspec.Arg, read map[string]bool) string {
	for _, name := range sc.sourceValues(a) {
		if v := sc.list.Values[name]; !read[name] && v != nil && commandspec.OrDefault(v.Flag, "") != "" && sc.flags.Changed(*v.Flag) {
			return name
		}
	}
	return ""
}

// refuseTwice refuses a value's flag typed beside the very argument it would
// give, when nothing else reads it: one of the two would be dropped without
// a word. pending are the arguments that may still read it. A command with
// Go code of its own may read any value, so it is left alone.
func (sc *valueScope) refuseTwice(g *gathered, c *commandspec.Command, pending []*commandspec.Arg) error {
	if g.fs.cc == nil || c.Custom != nil {
		return nil
	}
	read := sc.valuesRead(g, pending)
	for _, a := range c.Args {
		_, given := getVar(g.vars, a)
		given = given || a.Field != "" && g.gave[a.Var] && objectSays(g.vars, a)
		if !given || g.sourced[a] {
			continue
		}
		if name := sc.typedUnread(a, read); name != "" {
			return usage("--%s has nothing to fill: %s is given itself; give one of the two", specText(*sc.list.Values[name].Flag), specText(a.Name))
		}
	}
	return nil
}

// flagsFor are the flags of the values that argument a's source still lacks
// ("--ws with --project"), "" when it has none: those nothing else gives,
// else those whose lookup found nothing. A page size the runner's --limit
// fills has that one.
func (sc *valueScope) flagsFor(a *commandspec.Arg) specText {
	if a.Global != "" {
		return specText(sc.flagName(a.Global))
	}
	var open, asked []specText
	sc = sc.forArg(a)
	for _, name := range sc.sourceValues(a) {
		v := sc.list.Values[name]
		if v == nil || commandspec.OrDefault(v.Flag, "") == "" || sc.flags.lookup(*v.Flag) == nil {
			continue
		}
		_, given := sc.given[name]
		if rv, _, err := sc.findValue(name, false); err != nil || rv.set || given {
			continue
		}
		into := &open
		if v.Fallback != nil {
			into = &asked
		}
		if flag := "--" + specText(*v.Flag); !slices.Contains(*into, flag) {
			*into = append(*into, flag)
		}
	}
	if len(open) == 0 {
		open = asked
	}
	return joinedTexts(open, " with ")
}
