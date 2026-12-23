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
	turnGiven  turn = iota // the command line, a file, stdin, a default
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
	for g.turn = turnGiven; ; g.turn++ {
		g.later = nil
		for _, a := range args {
			if err := inv.gather(g, c, a); err != nil {
				return err
			}
		}
		inv.seen.secretVars(g.vars, secret)
		known := g.vars
		if len(g.later) > 0 {
			known = withAwaited(g.vars, g.later)
		}
		if g.turn == turnGiven || len(g.later) < len(args) {
			if err := inv.admitCall(c, known, g.flagged); err != nil {
				return err
			}
		}
		if g.turn == turnGiven {
			if err := ready(); err != nil {
				return err
			}
		}
		if args = g.later; len(args) == 0 {
			return nil
		}
		if g.turn == turnApp {
			for _, a := range args {
				if err := inv.lookupReady(a); err != nil {
					return err
				}
			}
		}
	}
}

// turnOf is the turn argument a, which nobody gave, has to wait for; now is
// the turn being taken: from turnApp on the app may be asked.
func (inv *invocation) turnOf(a *commandspec.Arg, now turn) (turn, error) {
	switch {
	case a.Source == nil:
		if a.Secret && commandspec.AlwaysNeeded(inv.list, a) {
			return turnPrompt, nil
		}
		return turnGiven, nil
	case a.Source.Value == "":
		return turnLookup, nil
	}
	name := a.Source.Value
	v := inv.list.Values[name]
	switch {
	case v == nil || inv.valueAtHand(name, v):
		return turnGiven, nil
	case inv.app.opts.Value != nil && now < turnApp:
		return turnApp, nil
	case !a.Required || v.Fallback == nil:
		return turnGiven, nil // nothing to look up: set, or missing
	}
	rv, _, err := inv.findValue(name, false)
	if err != nil || rv.set {
		return turnGiven, err
	}
	return turnLookup, nil
}

// valueAtHand reports whether a value is known without asking the app or
// the API: found earlier in the run, or given with its flag.
func (inv *invocation) valueAtHand(name string, v *commandspec.Value) bool {
	if rv, ok := kept(inv.cache, inv.cache.values, name); ok && rv.set {
		return true
	}
	if commandspec.OrDefault(v.Flag, "") == "" {
		return false
	}
	rv, err := inv.valueOfFlag(v)
	return rv.set || err != nil
}

// awaited stands in a check of a call for a value still to be asked for.
type awaited struct{}

// withAwaited is a copy of a call's variables with every argument that
// will have a value, but has not yet, awaited. An optional one counts only
// where its object is sent anyway: it alone may never send the object.
func withAwaited(vars map[string]any, later []*commandspec.Arg) map[string]any {
	out := output.Clone(vars).(map[string]any)
	for _, a := range later {
		if a.Required || parentSent(out, a) && a.Field != "" {
			setVar(out, a, awaited{})
		}
	}
	return out
}

// lookupReady checks what looking up argument a needs, before the first
// request: every value it reads is there or can be looked up in turn, and
// fits the variable it fills.
func (inv *invocation) lookupReady(a *commandspec.Arg) error {
	if a.Source.Value != "" {
		return inv.valueReady(a.Source.Value, map[string]bool{})
	}
	b := inv.list.Arguments[a.Source.Resolve]
	if b == nil || b.Resolve == nil || !a.Required && !inv.canResolve(a.Source.Resolve) {
		return nil
	}
	seen := map[string]bool{}
	for _, u := range b.Resolve.Uses {
		if err := inv.valueReady(u, seen); err != nil {
			return err
		}
	}
	return inv.documentReady(b.Resolve.Query, seen)
}

// valueReady is lookupReady of one value that must be set.
func (inv *invocation) valueReady(name string, seen map[string]bool) error {
	if seen[name] {
		return nil // checked, or a circle its lookup reports
	}
	seen[name] = true
	rv, _, err := inv.findValue(name, false)
	if err != nil || rv.set {
		return err
	}
	if fb := inv.list.Values[name].Fallback; fb != nil {
		return inv.documentReady(fb.Query, seen)
	}
	_, err = inv.value(name, true) // says that it is not set, and what gives it
	return err
}

// documentReady checks the values that fill a lookup document's variables.
func (inv *invocation) documentReady(doc string, seen map[string]bool) error {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil // docVars reports it
	}
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			name := vd.Variable
			if _, isValue := inv.list.Values[name]; !isValue {
				continue
			}
			if needed(vd) {
				if err := inv.valueReady(name, seen); err != nil {
					return err
				}
			}
			rv, _, err := inv.findValue(name, false)
			if err != nil {
				return err
			}
			if rv.set {
				if _, err := inv.admitLookupVar(vd, rv); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// needed reports whether a document cannot run without a variable.
func needed(vd *ast.VariableDefinition) bool { return vd.Type.NonNull && vd.DefaultValue == nil }
