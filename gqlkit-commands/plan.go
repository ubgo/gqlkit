package commands

import (
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What a run looks up, and what it asks with, is one plan. It hangs on what
// is at hand (given, typed, the app's settings, a default) and on the list,
// never on what the run happened to look up before: every command, every
// order of Ctx.Value and a dry run ask the same questions.
//
// A lookup reads the values its document has variables for, and a fallback
// those its Pick names too. One it cannot do without is looked up, or the
// run is refused. One it can do without is looked up as well where that can
// be done, and is left out where a value it needs is missing, or where its
// own lookup leads back to the one that asks.
//
// The plan also says which flags are read. A value's flag that is typed and
// that nothing in the plan reads is refused, with what made it needless.

// atHand is a value known without asking the API; done is false when only a
// lookup could give it. Before the app's turn (app false) the app is not
// asked: a value with a default is at hand then too, since one of the two
// gives it.
func (sc *valueScope) atHand(name string, app bool) (rv resolvedValue, done bool, err error) {
	if rv, ok := sc.given[name]; ok {
		return rv, true, nil
	}
	if !app && sc.app.opts.Value != nil {
		v := sc.list.Values[name]
		if sc.typed(name) {
			rv, err = sc.valueOfFlag(v)
		}
		return rv, rv.set || v.Default != nil, err
	}
	rv, _, err = sc.findValue(name, false)
	if rv.source == ValueFromFallback {
		return resolvedValue{}, false, err // looked up before: not what the plan goes by
	}
	return rv, rv.set, err
}

// asks reports whether a lookup that can do without the value called name
// has it looked up. from is the value whose fallback asks, "" for a list
// lookup.
func (sc *valueScope) asks(name, from string, app bool) (bool, error) {
	if len(sc.list.Values) == 0 || sc.list.Values[name].Fallback == nil {
		return false, nil
	}
	behind := map[string]bool{}
	for open := []string{name}; len(open) > 0; open = open[1:] {
		if behind[open[0]] {
			continue
		}
		_, done, err := sc.atHand(open[0], app)
		if err != nil {
			return false, err
		}
		if behind[open[0]] = true; !done {
			open = append(open, sc.list.FallbackReads(open[0])...)
		}
	}
	if from != "" && behind[from] || !app {
		return from == "" || !behind[from], nil
	}
	missing, err := sc.valueLacks(name, false, map[string]bool{})
	return missing == "", err
}

// optionalValue is a value that a lookup can do without, as the plan has it:
// not set where it is left out, or where its lookup finds nothing.
func (sc *valueScope) optionalValue(name, from string) (resolvedValue, error) {
	rv, done, err := sc.atHand(name, true)
	if done || err != nil {
		return rv, err
	}
	if ok, err := sc.asks(name, from, true); err != nil || !ok {
		return resolvedValue{}, err
	}
	if missing, err := sc.valueLacks(name, true, map[string]bool{}); err != nil || missing != "" {
		keep(sc.cache, sc.cache.lacked, missing, true)
		return resolvedValue{}, err
	}
	rv, _, err = sc.findValue(name, true)
	return rv, err
}

// fallbackInput is what a value's fallback is asked with: its document's
// variables, and the values its Pick reads.
func (sc *valueScope) fallbackInput(name string, f *commandspec.Fallback) (vars, picks map[string]any, err error) {
	if vars, err = sc.docVars(f.Query, nil, name); err != nil {
		return nil, nil, err
	}
	picks = map[string]any{}
	for v := range sc.list.Values {
		picks[v] = nil // a value that is not set is null, not an unknown variable
	}
	needs := sc.list.DocumentNeeds(f.Query)
	for _, v := range sc.list.LookupReads(f.Query, f.Pick) {
		find := sc.optionalValue
		if slices.Contains(needs, v) {
			find = func(name, _ string) (resolvedValue, error) { return sc.value(name) }
		}
		rv, err := find(v, name)
		if err != nil {
			return nil, nil, err
		}
		if rv.set {
			sc.uses(v)
			picks[v] = rv.v
		}
	}
	return vars, picks, nil
}

// readsOf are the values that filling argument a reads, the lookups on the
// way included: true for one read from its own sources, false for one that
// the call gives itself.
func (sc *valueScope) readsOf(a *commandspec.Arg, app bool) (map[string]bool, error) {
	sc = sc.forArg(a)
	read, done := map[string]bool{}, map[string]bool{}
	var walk func(names, needs []string, from string) error
	walk = func(names, needs []string, from string) error {
		for _, name := range names {
			if sc.list.Values[name] == nil {
				continue
			}
			if _, given := sc.given[name]; given {
				read[name] = false
				continue
			}
			read[name] = true
			_, known, err := sc.atHand(name, app)
			if err != nil {
				return err
			}
			asked := !known && sc.list.Values[name].Fallback != nil && !done[name]
			if asked && !slices.Contains(needs, name) {
				if asked, err = sc.asks(name, from, app); err != nil {
					return err
				}
			}
			if !asked {
				continue
			}
			done[name] = true
			if err := walk(sc.list.FallbackReads(name), sc.list.DocumentNeeds(sc.list.Values[name].Fallback.Query), name); err != nil {
				return err
			}
		}
		return nil
	}
	return read, walk(sc.list.SourceReads(a), sc.list.SourceValues(a), "")
}

// valuesRead are the values that filled an argument or that looking up those
// of open reads.
func (sc *valueScope) valuesRead(g *gathered, open []*commandspec.Arg, app bool) (map[string]bool, error) {
	read := map[string]bool{}
	for a := range g.sourced {
		if a.Source.Value != "" {
			read[a.Source.Value] = true
		}
	}
	for _, a := range open {
		if g.left[a] {
			continue
		}
		of, err := sc.readsOf(a, app)
		if err != nil {
			return nil, err
		}
		for name, own := range of {
			read[name] = read[name] || own
		}
	}
	return read, nil
}

// typedUnread is a value that a's source may read, whose flag the person
// typed and that is not in read, "" when there is none. A flag that is an
// argument's own too gave that argument.
func (sc *valueScope) typedUnread(a *commandspec.Arg, read map[string]bool) string {
	for _, name := range sc.list.ValuesBehind(sc.list.SourceReads(a)...) {
		if !read[name] && sc.typed(name) && !sc.sharedFlag(name) {
			return name
		}
	}
	return ""
}

// refuseUnread refuses a value's flag that was typed and that nothing in the
// run reads: it would be dropped without a word. open are the arguments that
// may still read it, app says that the app's settings are known. A command
// with Go code of its own may read any value, so it is left alone.
func (sc *valueScope) refuseUnread(g *gathered, c *commandspec.Command, open []*commandspec.Arg, app bool) error {
	if g.fs.cc == nil || c.Custom != nil {
		return nil
	}
	typed := slices.DeleteFunc(slices.Clone(c.Values), func(name string) bool { return !sc.typed(name) })
	if len(typed) == 0 {
		return nil
	}
	read, err := sc.valuesRead(g, open, app)
	if err != nil {
		return err
	}
	// Argument by argument: the first says what makes a flag needless.
	for _, a := range c.Args {
		if name := sc.typedUnread(a, read); name != "" {
			return sc.needless(g, c, name, app)
		}
	}
	for _, name := range typed {
		if !read[name] {
			return sc.needless(g, c, name, app)
		}
	}
	return nil
}

// uses notes that a value from its own sources went into a lookup or an
// argument.
func (sc *valueScope) uses(name string) {
	if _, given := sc.given[name]; !given {
		keep(sc.cache, sc.cache.used, name, true)
	}
}

// refuseUnused is refuseUnread once the lookups are done: one that found
// nothing may have left out another, for which the person typed a flag.
func (sc *valueScope) refuseUnused(g *gathered, c *commandspec.Command) error {
	if g.fs.cc == nil || c.Custom != nil {
		return nil
	}
	for _, name := range c.Values {
		if used, _ := kept(sc.cache, sc.cache.used, name); used || !sc.typed(name) {
			continue
		}
		for _, lacked := range c.Values {
			if none, _ := kept(sc.cache, sc.cache.lacked, lacked); none {
				if _, err := sc.value(lacked); err != nil {
					return err // says what is not set, and what gives it
				}
			}
		}
	}
	return nil
}

// needless is the error of a typed flag of the value called name that
// nothing reads: it says what stands in its way.
func (sc *valueScope) needless(g *gathered, c *commandspec.Command, name string, app bool) error {
	flag := specText(*sc.list.Values[name].Flag)
	behind := func(names []string) bool { return slices.Contains(sc.list.ValuesBehind(names...), name) }
	for _, a := range c.Args {
		_, given := getVar(g.vars, a)
		given = given || a.Field != "" && g.gave[a.Var] && objectSays(g.vars, a)
		if given && !g.sourced[a] && behind(sc.list.SourceReads(a)) {
			return usage("--%s has nothing to fill: %s is given itself; give one of the two", flag, specText(a.Name))
		}
	}
	for _, a := range c.Args {
		of := sc.forArg(a)
		for _, v := range sc.list.ValuesBehind(sc.list.SourceReads(a)...) {
			if v == name || !behind([]string{v}) {
				continue
			}
			rv, done, err := of.atHand(v, app)
			switch {
			case err != nil:
				return err
			case done && rv.source == ValueFromFlag:
				return usage("--%s has nothing to fill: it only looks up %s, which is given itself; give one of the two", flag, specText(v))
			case done && rv.source == ValueFromApp:
				return usage("--%s has nothing to fill: it only looks up %s, which the app's settings give; leave --%s out", flag, specText(v), flag)
			case done:
				return usage("--%s has nothing to fill: it only looks up %s, which has a default; leave --%s out", flag, specText(v), flag)
			}
			if missing, err := of.valueLacks(v, false, map[string]bool{}); err != nil || missing != "" {
				if err == nil {
					_, err = of.value(missing) // says what is not set, and what gives it
				}
				return sc.orItself(g, c, a, err)
			}
		}
	}
	return usage("--%s has nothing to fill: no lookup of this run reads it; leave it out", flag)
}
