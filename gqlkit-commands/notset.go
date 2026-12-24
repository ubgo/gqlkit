package commands

import (
	"errors"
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

// orItself is err with the ways of argument a's own added, when err says
// that a value a's source reads is not set.
func (inv *invocation) orItself(g *gathered, c *commandspec.Command, a *commandspec.Arg, err error) error {
	var e *Error
	if !errors.As(err, &e) || e.lacks == nil || a.Source == nil {
		return err
	}
	name, ways := e.lacks.name, e.lacks.ways
	own := inv.ownWays(g, c, a)
	if a.Source.Value == name {
		// The value is the argument: its ways and the value's are one list,
		// the app's settings last.
		at := len(ways)
		if inv.app.opts.Value != nil {
			at--
		}
		return inv.notSet(name, slices.Insert(slices.Clone(ways), at, own...), nil)
	}
	return inv.notSet(name, ways, append(inv.valuesInstead(a, name), own...))
}

// ownWays are the ways the person has to give argument a itself on this
// command line: its word, its flag, --<flag>-stdin for a secret, the flag of
// the object it is a field of. A flag the app hides is not named. There is
// none under Ctx.Call, nor where a flag already typed would be left with
// nothing to fill (refuseTwice).
func (inv *invocation) ownWays(g *gathered, c *commandspec.Command, a *commandspec.Arg) []specText {
	if g.fs.cc == nil {
		return nil
	}
	others := slices.DeleteFunc(slices.Clone(c.Args), func(o *commandspec.Arg) bool { return o == a || g.flagged[o] || g.left[o] })
	if c.Custom == nil && inv.typedUnread(a, inv.valuesRead(g, others)) != "" {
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

// valuesInstead are the flags of the values between argument a and the value
// called name, which only their fallbacks read: with one of them given,
// name is not needed.
func (inv *invocation) valuesInstead(a *commandspec.Arg, name string) []specText {
	var flags []specText
	for between := range inv.needsWithout(a, "") {
		v := inv.list.Values[between]
		flag := commandspec.OrDefault(v.Flag, "")
		if between == name || flag == "" || inv.flags.lookup(flag) == nil || inv.needsWithout(a, between)[name] {
			continue
		}
		if rv, _, err := inv.findValue(between, false); err == nil && !rv.set {
			flags = append(flags, "--"+specText(*v.Flag))
		}
	}
	slices.Sort(flags)
	return flags
}

// needsWithout are the values a's source needs, those their fallbacks need
// included, as if the one called given were given.
func (inv *invocation) needsWithout(a *commandspec.Arg, given string) map[string]bool {
	needs := map[string]bool{}
	todo := inv.sourceValues(a)
	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]
		v := inv.list.Values[name]
		if v == nil || needs[name] || name == given {
			continue
		}
		needs[name] = true
		if v.Fallback != nil {
			todo = append(todo, inv.documentNeeds(v.Fallback.Query)...)
		}
	}
	return needs
}
