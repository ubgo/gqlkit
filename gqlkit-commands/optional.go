package commands

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A named value or a lookup fills an argument alike whether the schema needs
// it or not. What one adds that is nullable, or that a hook gave a default,
// is that a run can do without its source (mustFill): where nothing gives a
// value the source reads, it takes the default or is left out. That is
// decided here, before the first lookup, as is what may not be left out
// without a word: a value's flag the person typed is used, or the run is
// refused.

// mustFill reports whether argument a's source has to give it: the schema
// requires it and no default is sent in its place.
func mustFill(a *commandspec.Arg) bool { return a.Required && !hasDefault(a) }

// hasDefault reports whether the run sends a default for argument a where
// nothing else gives it (defaultValue).
func hasDefault(a *commandspec.Arg) bool { return a.SendDefault && a.Default != nil }

// planLookups decides, once the command line and the app have given what
// they have, which of the arguments still open are looked up; the others are
// left to their default, or out (g.left). It refuses a flag the person typed that nothing would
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
		if !mustFill(a) {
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
	unused := func(open []*commandspec.Arg) error {
		read, err := sc.valuesRead(g, open, true)
		if err != nil {
			return err
		}
		for _, s := range lacking {
			if sc.typedUnread(s.a, read) != "" {
				_, err := sc.forArg(s.a).value(s.missing) // says what is not set, and what gives it
				return sc.orItself(g, c, s.a, err)
			}
		}
		return nil
	}
	asked := open
	open, err := sc.startObjects(g, c, open)
	if err != nil {
		return cmp.Or(unused(asked), err) // what the typed flag lacks says more than what the object does
	}
	if err := sc.refuseSplit(g, c, open); err != nil {
		return err
	}
	if err := unused(open); err != nil {
		return err
	}
	if err := sc.refuseUnread(g, c, open, true); err != nil {
		return err
	}
	g.open = open
	for _, a := range open {
		if err := sc.lookupReady(a); err != nil {
			return sc.orItself(g, c, a, err)
		}
	}
	return nil
}

// lookedUpEmpty reports whether argument a goes without its source because a
// fallback its lookup reads found nothing, which only the API's answer tells.
// With a flag the person typed for that lookup it is an error.
func (sc *valueScope) lookedUpEmpty(g *gathered, a *commandspec.Arg) (bool, error) {
	if mustFill(a) || a.Source == nil || a.Source.Resolve == "" {
		return false, nil
	}
	missing, err := sc.sourceLacks(a, true)
	if err != nil || missing == "" {
		return false, err
	}
	return true, sc.foundNothing(g, a, missing)
}

// foundNothing leaves argument a out, as the lookup of the value called
// missing found nothing. That is an error where the person typed a flag for a,
// and nothing else the run sends reads it.
func (sc *valueScope) foundNothing(g *gathered, a *commandspec.Arg, missing string) error {
	if g.turn < turnLookup {
		return nil // nothing was looked up: refuseUnread has its say
	}
	g.left[a] = true
	read, err := sc.valuesRead(g, g.open, true)
	if err == nil && g.fs.cc != nil && sc.typedUnread(a, read) != "" {
		_, err = sc.forArg(a).value(missing)
	}
	return err
}

// sourceLacks is the first value that a's source cannot do without and that
// nothing gives, "" when there is none. A fallback counts as giving one
// until ask runs it.
func (sc *valueScope) sourceLacks(a *commandspec.Arg, ask bool) (string, error) {
	seen := map[string]bool{}
	sc = sc.forArg(a)
	for _, name := range sc.list.SourceValues(a) {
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
	for _, n := range sc.list.DocumentNeeds(fb.Query) {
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

// startObjects leaves out, of the arguments to look up, a field of an
// input object that the run does not send otherwise, where the object would
// lack a required field: nobody gave that object, and a fallback does not
// make the run need more. One whose value is at hand starts the object, as a
// default does, and what is missing is refused; so is an object the call
// needs that nothing starts.
func (sc *valueScope) startObjects(g *gathered, c *commandspec.Command, open []*commandspec.Arg) ([]*commandspec.Arg, error) {
	known := sc.withAwaited(c, g.vars, open)
	whole := slices.DeleteFunc(slices.Clone(open), func(a *commandspec.Arg) bool { return a.Field != "" })
	for _, a := range g.later {
		if g.left[a] && hasDefault(a) {
			sc.list.FillField(c, known, a, awaited{})
		}
	}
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
			sc.list.FillField(c, known, a, awaited{})
		}
	}
	with := func(args []*commandspec.Arg) (map[string]any, error) {
		vars := output.Clone(known).(map[string]any)
		for _, a := range args {
			sc.list.FillField(c, vars, a, awaited{})
		}
		return vars, sc.admitGathered(g, c, vars, whole)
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
	for _, name := range sc.list.SourceValues(a) {
		if rv, _, err := sc.findValue(name, false); err != nil || !rv.set {
			return true, err
		}
	}
	return false, nil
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
	for _, name := range sc.list.SourceValues(a) {
		v := sc.list.Values[name]
		if sc.valueFlag(name) == "" {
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
