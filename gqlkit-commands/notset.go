package commands

import (
	"errors"
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// An error that says a value is not set names each way that gives it on this
// command line, and no other: a person or a script takes the way it names.
// The value knows its own (its flag, the app's settings); what the value was
// for knows the rest: an argument it fills may have a word, a flag or a
// secret's --<flag>-stdin, and what a lookup was to find may be given itself.

// lackedValue is a value nothing gave: its name, and what a person can give
// it with (its flag, the app's settings).
type lackedValue struct {
	name string
	ways []specText
}

// lacksValue is the exit-2 error of a value nothing gave.
func (inv *invocation) lacksValue(name string, ways []specText) *Error {
	e := inv.notSet(name, ways, nil)
	e.lacks = &lackedValue{name: name, ways: ways}
	return e
}

// notSet says that a value is not set: ways give it, and with instead given
// it is not needed.
func (inv *invocation) notSet(name string, ways, instead []specText) *Error {
	v := inv.list.Values[name]
	ways = distinct(ways)
	say := usage("%s is not set", specText(name))
	if v.Fallback != nil {
		say = usage("%s is not set (its lookup found nothing)", specText(name))
	}
	switch {
	case len(ways) > 0 && len(instead) > 0:
		return say.then("; give it with %s, or give %s itself", joinedTexts(ways, ", or "), joinedTexts(instead, " or "))
	case len(ways) > 0:
		return say.then("; give it with %s", joinedTexts(ways, ", or "))
	case len(instead) > 0:
		return say.then("; give %s itself", joinedTexts(instead, " or "))
	case v.Fallback != nil:
		return say.then(", and nothing else can give it here")
	case commandspec.OrDefault(v.Flag, "") != "":
		return say.then(", and nothing can give it here: this command does not take --%s, and the app has no default or lookup for it and answers none in Options.Value", specText(*v.Flag))
	}
	return say.then(", and nothing can give it: the app declares no flag, default or lookup for it and answers none in Options.Value")
}

// distinct are ways without repeats, in their order.
func distinct(ways []specText) []specText {
	var out []specText
	for _, w := range ways {
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// orItself is err with the ways of argument a's own added, when err says
// that a value a's source reads is not set.
func (sc *valueScope) orItself(g *gathered, c *commandspec.Command, a *commandspec.Arg, err error) error {
	var e *Error
	if !errors.As(err, &e) || e.lacks == nil || a.Source == nil {
		return err
	}
	name, ways := e.lacks.name, e.lacks.ways
	own := sc.ownWays(g, c, a)
	settings := len(ways) // where the app's settings are, named last
	if sc.app.opts.Value != nil {
		settings--
	}
	if a.Source.Value == name { // the value is the argument
		return sc.notSet(name, slices.Insert(slices.Clone(ways), settings, own...), nil)
	}
	given := slices.Insert(slices.Clone(ways), settings, sc.waysOfFilled(g, c, name)...)
	return sc.notSet(name, given, append(sc.valuesInstead(g, c, a, name), own...))
}

// ownWays are the ways the person has to give argument a itself on this
// command line: its word, its flag, --<flag>-stdin for a secret, the flag of
// the object it is a field of. A flag the app hides is not named. There is
// none under Ctx.Call, nor where a flag already typed would be left with
// nothing to fill (refuseUnread).
func (sc *valueScope) ownWays(g *gathered, c *commandspec.Command, a *commandspec.Arg) []specText {
	if g.fs.cc == nil {
		return nil
	}
	others := slices.DeleteFunc(slices.Clone(c.Args), func(o *commandspec.Arg) bool { return o == a || g.flagged[o] || g.left[o] })
	if read, err := sc.valuesRead(g, others, true); err != nil || c.Custom == nil && sc.typedUnread(a, read) != "" {
		return nil
	}
	var ways []specText
	flag := func(name, more specText) {
		if fl := g.fs.lookup(string(name)); fl != nil && !fl.Hidden {
			ways = append(ways, "--"+name+more)
		}
	}
	if a.Positional > 0 {
		ways = append(ways, specText(commandspec.EnvName(a.Name)))
	}
	switch {
	case a.Flag == "":
	case a.Secret:
		flag(specText(a.Flag)+"-stdin", "")
	default:
		flag(specText(a.Flag), "")
	}
	for _, o := range c.Args {
		if a.Field == "" || o.Field != "" || o.Var != a.Var || o.Flag == "" || g.gave[a.Var] {
			continue
		}
		if a.Secret { // admitArgv refuses it inline
			flag(specText(o.Flag), " (a file or stdin)")
		} else {
			flag(specText(o.Flag), "")
		}
	}
	return ways
}

// waysOfFilled are the ways to give the value called name by an argument it
// fills, which the lookups of the call read then (valueScope): none where
// another argument it fills would hold a different one (refuseSplit).
func (sc *valueScope) waysOfFilled(g *gathered, c *commandspec.Command, name string) []specText {
	var ways []specText
	filled := filledBy(c, name)
	for _, a := range filled {
		if !slices.ContainsFunc(filled, func(o *commandspec.Arg) bool { return o != a && !g.left[o] }) {
			ways = append(ways, sc.ownWays(g, c, a)...)
		}
	}
	return ways
}

// valuesInstead are the ways to give the values between argument a and the
// value called name, which only their fallbacks read: with one of them
// given, name is not needed.
func (sc *valueScope) valuesInstead(g *gathered, c *commandspec.Command, a *commandspec.Arg, name string) []specText {
	var ways []specText
	for _, between := range slices.Sorted(maps.Keys(sc.needsWithout(a, ""))) {
		if between == name || sc.needsWithout(a, between)[name] {
			continue
		}
		if rv, _, err := sc.findValue(between, false); err != nil || rv.set {
			continue
		}
		if sc.valueFlag(between) != "" {
			ways = append(ways, "--"+specText(sc.valueFlag(between)))
		}
		if between != a.Source.Value {
			ways = append(ways, sc.waysOfFilled(g, c, between)...)
		}
	}
	return ways
}

// needsWithout are the values a's source needs, those their fallbacks need
// included, as if the one called given were given.
func (sc *valueScope) needsWithout(a *commandspec.Arg, given string) map[string]bool {
	needs := map[string]bool{}
	todo := sc.list.SourceValues(a)
	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]
		v := sc.list.Values[name]
		if v == nil || needs[name] || name == given {
			continue
		}
		if rv := sc.given[name]; rv.set {
			continue
		}
		needs[name] = true
		if v.Fallback != nil {
			todo = append(todo, sc.list.DocumentNeeds(v.Fallback.Query)...)
		}
	}
	return needs
}
