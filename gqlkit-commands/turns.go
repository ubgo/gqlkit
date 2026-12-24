package commands

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// A refused call sends nothing, lookups included: what can be known
// without asking anyone is read and checked first, for the whole call, and
// the API is asked last. The arguments are gathered in turns, and all that
// is there is checked before each next one.

// turn is what an argument's value has to wait for.
type turn int

const (
	turnTyped  turn = iota // the command line, a file, stdin, a Ctx.Call variable
	turnGiven              // a value at hand, a default
	turnPrompt             // the person at the no-echo prompt
	turnApp                // the app's Options.Value, which may send a lookup
	turnLookup             // the API: a value's fallback, a list lookup
)

// gatherInTurns gathers a call's arguments, each in its turn, and checks
// the call (admitCall). While some are awaited it is checked as far as it is
// known after each turn, those taken as given. ready, the caller's own
// checks, runs once what was given is checked; before the API is asked, so
// are the values its lookups read.
func (inv *invocation) gatherInTurns(g *gathered, c *commandspec.Command, args []*commandspec.Arg, secret map[string]bool, ready func() error) error {
	var err error
	if args, err = inv.gatherAll(g, c, args); err != nil {
		return err
	}
	g.openTyped(args)
	g.scope = g.scopeOf(inv, c)
	if err := g.scope.admitTypedValues(g, c, args); err != nil {
		return err
	}
	for g.turn = turnGiven; ; g.turn++ {
		if _, err := inv.gatherAll(g, c, args); err != nil {
			return err
		}
		inv.seen.secretVars(g.vars, secret)
		known := g.vars
		if len(g.later) > 0 {
			known = inv.withAwaited(c, g.vars, g.later)
		}
		if g.turn == turnGiven || len(g.later) < len(args) {
			if err := g.scope.admitGathered(g, c, known, g.later); err != nil {
				return err
			}
		}
		if g.turn == turnGiven {
			if err := ready(); err != nil {
				return err
			}
			if err := g.scope.refuseUnread(g, c, g.later, false); err != nil {
				return err
			}
		}
		if args = g.later; len(args) == 0 {
			if g.turn == turnLookup {
				return g.scope.refuseUnused(g, c)
			}
			return g.scope.refuseUnread(g, c, nil, true)
		}
		if g.turn == turnApp {
			if err := g.scope.planLookups(g, c, args); err != nil {
				return err
			}
		}
	}
}

// gatherAll gathers the arguments whose turn has come; the others are left
// for a later one (g.later).
func (inv *invocation) gatherAll(g *gathered, c *commandspec.Command, args []*commandspec.Arg) ([]*commandspec.Arg, error) {
	g.later = nil
	for _, a := range args {
		if err := inv.gather(g, c, a); err != nil {
			return nil, err
		}
	}
	return g.later, nil
}

// turnOf is the turn argument a, which nobody gave, has to wait for; now is
// the turn being taken: from turnApp on the app may be asked.
func (sc *valueScope) turnOf(a *commandspec.Arg, now turn) (turn, error) {
	switch {
	case a.Source == nil:
		if a.Secret && commandspec.AlwaysNeeded(sc.list, a) {
			return turnPrompt, nil
		}
		return turnGiven, nil
	case a.Source.Value == "":
		return turnLookup, nil
	}
	name := a.Source.Value
	v := sc.list.Values[name]
	switch {
	case v == nil || sc.valueAtHand(name, v):
		return turnGiven, nil
	case sc.app.opts.Value != nil && now < turnApp:
		return turnApp, nil
	case v.Fallback == nil:
		return turnGiven, nil // nothing to look up: set, or missing
	}
	rv, _, err := sc.findValue(name, false)
	if err != nil || rv.set {
		return turnGiven, err
	}
	return turnLookup, nil
}

// valueAtHand reports whether a value is known without asking the app or
// the API: found earlier in the run, or given with its flag.
func (sc *valueScope) valueAtHand(name string, v *commandspec.Value) bool {
	if rv, ok := sc.known(name); ok && rv.set {
		return true
	}
	if sc.valueFlag(name) == "" {
		return false
	}
	rv, err := sc.valueOfFlag(v)
	return rv.set || err != nil
}

// awaited stands in a check of a call for a value still to be asked for.
type awaited struct{}

// withAwaited is a copy of a call's variables with every argument that
// will have a value, but has not yet, awaited. An optional one with no
// default counts only where its object is sent anyway: it alone may never
// send the object.
func (inv *invocation) withAwaited(c *commandspec.Command, vars map[string]any, later []*commandspec.Arg) map[string]any {
	out := output.Clone(vars).(map[string]any)
	for _, a := range later {
		if a.Required || hasDefault(a) || parentSent(out, a) && a.Field != "" {
			inv.list.FillField(c, out, a, awaited{})
		}
	}
	return out
}

// lookupReady checks what looking up argument a needs, before the first
// request: every value it reads is there or can be looked up in turn, and
// fits the variable it fills.
func (sc *valueScope) lookupReady(a *commandspec.Arg) error {
	if a.Source.Value != "" {
		return sc.forArg(a).valueReady(a.Source.Value, map[string]bool{})
	}
	b := sc.list.Arguments[a.Source.Resolve]
	if b == nil || b.Resolve == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, u := range b.Resolve.Uses {
		if err := sc.valueReady(u, seen); err != nil {
			return err
		}
	}
	return sc.documentReady(&commandspec.Fallback{Query: b.Resolve.Query}, "", seen)
}

// valueReady is lookupReady of one value that must be set.
func (sc *valueScope) valueReady(name string, seen map[string]bool) error {
	if seen[name] {
		return nil // checked, or a circle its lookup reports
	}
	seen[name] = true
	rv, _, err := sc.findValue(name, false)
	if err != nil || rv.set {
		return err
	}
	if _, null := sc.given[name]; !null && sc.list.Values[name].Fallback != nil {
		fb := sc.list.Values[name].Fallback
		return sc.documentReady(fb, name, seen)
	}
	_, err = sc.value(name) // says that it is not set, and what gives it
	return err
}

// documentReady checks the values that a lookup reads: those that fill its
// document's variables, and those its pick reads. from is the value it is the
// fallback of, "" for a list lookup.
func (sc *valueScope) documentReady(f *commandspec.Fallback, from string, seen map[string]bool) error {
	for _, name := range sc.list.LookupReads(f.Query, f.Pick) {
		_, done, err := sc.atHand(name, true)
		asks := false
		if err == nil && !done {
			asks, err = sc.asks(name, from, true)
		}
		if err == nil && asks {
			err = sc.valueReady(name, seen)
		}
		if err != nil {
			return err
		}
	}
	q, err := parser.ParseQuery(&ast.Source{Input: f.Query})
	if err != nil {
		return nil // docVars reports it
	}
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			name := vd.Variable
			if _, isValue := sc.list.Values[name]; !isValue {
				continue
			}
			if needed(vd) {
				if err := sc.valueReady(name, seen); err != nil {
					return err
				}
			}
			rv, _, err := sc.findValue(name, false)
			if err != nil {
				return err
			}
			if rv.set {
				if _, err := sc.admitLookupVar(vd, rv); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// needed reports whether a document cannot run without a variable.
func needed(vd *ast.VariableDefinition) bool { return vd.Type.NonNull && vd.DefaultValue == nil }
