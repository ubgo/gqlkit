package commands

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// What a person (or a Ctx.Call) gives for an argument that a value fills is
// that value for the whole call: every lookup and fallback of the call reads
// it, and the value's own sources are not asked. Without it an id would be
// looked up in one workspace and sent with another.

// valueScope is the run's values and lookups as one call sees them.
type valueScope struct {
	*invocation
	// given are the values the call's own arguments give, by name; one that
	// is not set was given as null.
	given map[string]resolvedValue
}

// values are the run's values where no call gives any itself.
func (inv *invocation) values() *valueScope { return &valueScope{invocation: inv} }

// scopeOf is the scope call cl was gathered in.
func (inv *invocation) scopeOf(cl *call) *valueScope {
	if cl.scope != nil {
		return cl.scope
	}
	return inv.values()
}

// scopeOf is the scope of a call once what it was given is gathered. A
// value two arguments give differently is in it with the first of them
// (refuseSplit refuses the call where a lookup reads it). Its flag, typed
// beside one of several arguments it fills, says which one lookups read.
func (g *gathered) scopeOf(inv *invocation, c *commandspec.Command) *valueScope {
	sc := inv.values()
	given := map[string]resolvedValue{}
	for _, a := range c.Args {
		name, rv, ok := g.givesValue(a)
		if _, has := given[name]; !ok || has || g.fs.cc != nil && inv.typed(name) && len(filledBy(c, name)) > 1 {
			continue
		}
		own, _ := sc.known(name)
		if !own.set && inv.typed(name) {
			own, _ = inv.valueOfFlag(inv.list.Values[name])
		}
		if own.set && own.v == rv.v {
			continue // what the run has already: its lookups are asked once
		}
		given[name] = rv
	}
	sc.given = given
	return sc
}

// givesValue is the value argument a was given itself, by the name of the
// value that would have filled it; ok is false when nobody gave a.
func (g *gathered) givesValue(a *commandspec.Arg) (name string, rv resolvedValue, ok bool) {
	if a.Source == nil || a.Source.Value == "" || g.sourced[a] {
		return "", rv, false
	}
	x, has := getVar(g.vars, a)
	if !has && (a.Field == "" || !g.gave[a.Var] || !objectSays(g.vars, a)) {
		return "", rv, false
	}
	rv.label = specText(argLabel(a))
	if a.Flag == "" || g.fs.cc == nil {
		rv.label = specText(a.Name)
	}
	if x == nil {
		return a.Source.Value, rv, true
	}
	rv.set, rv.source, rv.v = true, ValueFromFlag, sourceText(a, x)
	return a.Source.Value, rv, true
}

// sourceText is the text of the value that would fill argument a with x.
func sourceText(a *commandspec.Arg, x any) string {
	switch b, isBool := x.(bool); {
	case a.Bool != nil:
		return strconv.FormatBool(textOf(x) == a.Bool.True)
	case a.Invert != nil && isBool:
		return strconv.FormatBool(!b)
	}
	return textOf(x)
}

// filledBy are the command's arguments a value fills.
func filledBy(c *commandspec.Command, name string) []*commandspec.Arg {
	var out []*commandspec.Arg
	for _, a := range c.Args {
		if a.Source != nil && a.Source.Value == name {
			out = append(out, a)
		}
	}
	return out
}

// ofQuestion is the scope a confirmation shows values in: a value that also
// filled an argument from its own sources is that one.
func (sc *valueScope) ofQuestion(g *gathered) *valueScope {
	given := maps.Clone(sc.given)
	for a := range g.sourced {
		delete(given, a.Source.Value)
	}
	return &valueScope{invocation: sc.invocation, given: given}
}

// turnFor is the turn argument a, which nobody gave, has to wait for: none
// is filled before all that is given is known.
func (g *gathered) turnFor(a *commandspec.Arg) (turn, error) {
	if g.turn == turnTyped {
		return turnGiven, nil
	}
	return g.scope.forArg(a).turnOf(a, g.turn)
}

// fromBase puts in what the run this call stands in for (base) has for
// argument a; done is false where it has none, or a lookup found it and has
// to run again: the call gives a value it reads itself.
func (g *gathered) fromBase(inv *invocation, c *commandspec.Command, a *commandspec.Arg) (done bool) {
	x, ok := baseValue(g.base, g.preset, c, a)
	if !ok {
		return false
	}
	if g.base.sourced[a] {
		if g.turn == turnTyped || g.lookedUpAnew(inv, c, a) {
			return false
		}
		g.sourced[a] = true
	}
	if a.Field == "" {
		x = output.Clone(x)
		for _, f := range c.Args { // put back, or looked up again, in its turn
			if f.Var == a.Var && f.Field != "" && g.base.sourced[f] {
				dropField(x, strings.Split(f.Field, "."))
			}
		}
	}
	setVar(g.vars, a, x)
	g.sized = g.sized || a.Global != "" && g.base.sized
	return true
}

// lookedUpAnew reports whether a Ctx.Call variable gives a value that
// argument a's lookup reads, and another one than the base had.
func (g *gathered) lookedUpAnew(inv *invocation, c *commandspec.Command, a *commandspec.Arg) bool {
	for name := range inv.values().reach(inv.argReads(a), func(string) bool { return true }) {
		for _, o := range filledBy(c, name) {
			if _, same := baseValue(g.base, g.preset, c, o); same {
				continue // not the call's
			}
			_, now, given := g.givesValue(o)
			was, _ := getVar(g.base.vars, o)
			if given && (!now.set || was == nil || sourceText(o, was) != now.v) {
				return true
			}
		}
	}
	return false
}

// dropField takes a field out of an input object.
func dropField(x any, path []string) {
	obj, ok := x.(map[string]any)
	switch {
	case !ok:
	case len(path) == 1:
		delete(obj, path[0])
	default:
		dropField(obj[path[0]], path[1:])
	}
}

// typed reports whether the person typed a value's flag.
func (inv *invocation) typed(name string) bool {
	v := inv.list.Values[name]
	return v != nil && commandspec.OrDefault(v.Flag, "") != "" && inv.flags.Changed(*v.Flag)
}

// forArg is the scope argument a is filled in: a value fills it from its own
// sources, whatever another argument of the call was given.
func (sc *valueScope) forArg(a *commandspec.Arg) *valueScope {
	if a.Source == nil {
		return sc
	}
	if _, ok := sc.given[a.Source.Value]; !ok {
		return sc
	}
	given := maps.Clone(sc.given)
	delete(given, a.Source.Value)
	return &valueScope{invocation: sc.invocation, given: given}
}

// known is a value the run has already, with what the call gives in place.
// One a fallback found is kept for what the call gave it to read (with).
func (sc *valueScope) known(name string) (resolvedValue, bool) {
	if rv, ok := sc.given[name]; ok {
		return rv, true
	}
	own, ok := kept(sc.cache, sc.cache.values, name)
	with := sc.with(name)
	if with == "" || own.set && own.source != ValueFromFallback {
		return own, ok
	}
	return kept(sc.cache, sc.cache.values, name+with)
}

// with marks what is kept of a value's fallback: the given values it reads,
// "" for none.
func (sc *valueScope) with(name string) string {
	v := sc.list.Values[name]
	if len(sc.given) == 0 || v == nil || v.Fallback == nil {
		return ""
	}
	return sc.withRead(documentReads(v.Fallback.Query, v.Fallback.Pick))
}

// withRead is with of a lookup that reads names.
func (sc *valueScope) withRead(names []string) string {
	read := map[string]string{}
	for name := range sc.reach(names, func(string) bool { return true }) {
		if rv, ok := sc.given[name]; ok {
			read[name] = rv.v
		}
	}
	if len(read) == 0 {
		return ""
	}
	b, _ := json.Marshal(read)
	return "\x00" + string(b)
}

// reach is names with the values their fallbacks read in turn, but for a
// given one's, and only through those that follow says are looked up.
func (sc *valueScope) reach(names []string, follow func(name string) bool) map[string]bool {
	out := map[string]bool{}
	for open := slices.Clone(names); len(open) > 0; open = open[1:] {
		name := open[0]
		v := sc.list.Values[name]
		if v == nil || out[name] {
			continue
		}
		out[name] = true
		if _, given := sc.given[name]; !given && v.Fallback != nil && follow(name) {
			open = append(open, documentReads(v.Fallback.Query, v.Fallback.Pick)...)
		}
	}
	return out
}

// jqVariable is a variable in a jq expression.
var jqVariable = regexp.MustCompile(`\$([A-Za-z_]\w*)`)

// documentReads are the names a lookup may read a value by: its document's
// variables, needed or not, and those of its pick.
func documentReads(doc, pick string) []string {
	var names []string
	if q, err := parser.ParseQuery(&ast.Source{Input: doc}); err == nil {
		for _, op := range q.Operations {
			for _, vd := range op.VariableDefinitions {
				names = append(names, vd.Variable)
			}
		}
	}
	for _, m := range jqVariable.FindAllStringSubmatch(pick, -1) {
		names = append(names, m[1])
	}
	return names
}

// lookupReads are the names a list lookup may read a value by.
func lookupReads(r *commandspec.Resolve) []string {
	return append(slices.Clone(r.Uses), documentReads(r.Query, r.Pick)...)
}

// argReads are the names that filling argument a from its source may read,
// but for the value that fills it.
func (inv *invocation) argReads(a *commandspec.Arg) []string {
	if a.Source == nil {
		return nil
	}
	if b := inv.list.Arguments[a.Source.Resolve]; b != nil && b.Resolve != nil {
		return lookupReads(b.Resolve)
	}
	if v := inv.list.Values[a.Source.Value]; v != nil && v.Fallback != nil {
		return documentReads(v.Fallback.Query, v.Fallback.Pick)
	}
	return nil
}

// refuseSplit refuses a call where a lookup reads a value that fills two
// arguments, and they hold (or may come to hold) two different things: the
// lookup cannot know which is meant. open are the arguments to look up.
func (sc *valueScope) refuseSplit(g *gathered, c *commandspec.Command, open []*commandspec.Arg) error {
	for _, a := range open {
		read := sc.forArg(a).reach(sc.argReads(a), func(name string) bool {
			rv, _, err := sc.findValue(name, false)
			return err == nil && !rv.set
		})
		if a.Source.Value != "" {
			if own, _, err := sc.forArg(a).findValue(a.Source.Value, false); err != nil || own.set {
				continue // at hand: its fallback is not sent
			}
		}
		for _, name := range slices.Sorted(maps.Keys(read)) {
			one, given := sc.given[name]
			if !given {
				continue
			}
			for _, o := range filledBy(c, name) {
				differs, err := sc.differs(g, o, one)
				if err != nil {
					return err
				}
				if differs {
					return sc.splitError(g, a, o, name, one)
				}
			}
		}
	}
	return nil
}

// differs reports whether argument o holds, or may come to hold, another
// value than one.
func (sc *valueScope) differs(g *gathered, o *commandspec.Arg, one resolvedValue) (bool, error) {
	if _, rv, ok := g.givesValue(o); ok {
		return rv.set != one.set || rv.v != one.v, nil
	}
	if g.left[o] {
		return false, nil
	}
	own, _, err := sc.forArg(o).findValue(o.Source.Value, false)
	return !own.set || own.v != one.v, err
}

func (sc *valueScope) splitError(g *gathered, a, o *commandspec.Arg, name string, one resolvedValue) error {
	say := "give " + specText(a.Name) + " itself"
	if v := sc.list.Values[name]; g.fs.cc != nil && commandspec.OrDefault(v.Flag, "") != "" && sc.flags.lookup(*v.Flag) != nil {
		say = "say which with --" + specText(*v.Flag)
	}
	other := specText(o.Name)
	if _, rv, ok := g.givesValue(o); ok {
		other = rv.label
	}
	return usage("%s is looked up with the value %s, and %s and %s may differ in it: give both the same, or %s", specText(a.Name), specText(name), one.label, other, say)
}
