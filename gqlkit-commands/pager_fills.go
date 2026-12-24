package commands

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A paged run puts the page size and the position into each request itself,
// so a call is checked as its first page is sent: what the run fills is never
// missing from it.

// pageRun is how a call is paged: up to limit items (0: to the end).
type pageRun struct{ limit int }

// pageRun is how the run's --all and --limit page c, nil when they do not.
func (inv *invocation) pageRun(c *commandspec.Command) *pageRun {
	if c.Paging == nil || !inv.g.all && inv.g.limit == 0 {
		return nil
	}
	return &pageRun{limit: inv.g.limit}
}

// admitGathered is admitCall of the variables gathered so far, with what the
// first page of a paged run puts in beside them. That is not kept: a size or
// a position in the call is one somebody gave. later are the arguments that
// may still get a value.
func (sc *valueScope) admitGathered(g *gathered, c *commandspec.Command, vars map[string]any, later []*commandspec.Arg) error {
	if g.pages == nil || c.Paging == nil {
		return sc.admitCall(g, c, vars, later)
	}
	p := sc.newPagerTo(c, &call{vars: vars, sized: g.sized, typed: g.typed, filled: g.filled, secretVars: g.secret}, nil, g.pages.limit)
	first, added := p.firstVars(), []*commandspec.Arg(nil)
	g.paged = map[*commandspec.Arg]bool{p.limitArg: true, p.offsetArg: true, p.pageArg: true, p.cursorArg: true}
	defer func() { g.paged = nil }()
	sent := output.Clone(vars).(map[string]any)
	for _, a := range []*commandspec.Arg{p.limitArg, p.offsetArg, p.pageArg, p.cursorArg} {
		if a == nil {
			continue
		}
		if _, there := vars[a.Var]; !there && first[a.Var] != nil {
			sent[a.Var] = first[a.Var] // the whole of an object nobody gave
			continue
		}
		v, fills := getVar(first, a)
		if _, given := getVar(vars, a); fills && !given && parentSent(sent, a) {
			setVar(sent, a, v)
			added = append(added, a)
		}
	}
	if err := sc.admitCall(g, c, sent, later); err != nil {
		return err
	}
	for _, a := range added {
		dropVar(sent, a)
	}
	for name := range vars {
		vars[name] = sent[name] // as admitCall reads it
	}
	return nil
}

// dropVar takes a field argument's value out of the variables.
func dropVar(vars map[string]any, a *commandspec.Arg) {
	obj, last := vars[a.Var].(map[string]any), a.Field
	for {
		head, rest, nested := strings.Cut(last, ".")
		if !nested {
			delete(obj, last)
			return
		}
		obj, _ = obj[head].(map[string]any)
		last = rest
	}
}
