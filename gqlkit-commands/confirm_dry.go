package commands

import (
	"slices"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A dry run looks nothing up, so its confirmation has stand-ins where the
// run's has what a lookup finds. What hangs on one is not known, and the dry
// run says so ("confirmUnsure") instead of taking the stand-in for an answer.
const (
	// unsureAsks: whether the run asks at all. The question is shown.
	unsureAsks = "asks"
	// unsureText: the question shows a stand-in.
	unsureText = "text"
	// unsureMatch: the value to type back, so --confirm is not compared; or
	// there is none, and a run that asks is refused.
	unsureMatch = "match"
)

// dryConfirm is what a dry run shows of a confirmation: the question the run
// asks, or may ask, and what of it only the run knows.
func (inv *invocation) dryConfirm(c *commandspec.Command, cl *call, named bool) error {
	inv.question, inv.unsure = "", nil
	if c.Confirm == nil {
		return nil
	}
	vars, whole := inv.asServed(c, cl)
	pending := inv.pendingAt(vars, nil)
	asks, err := true, error(nil)
	if inv.conditionReads(c.Confirm, pending) {
		inv.unsure = append(inv.unsure, unsureAsks)
	} else if asks, err = confirmAsks(c, vars); err != nil {
		return err // the real run fails there too
	}
	var noValue error // to type back: a run that asks ends with it, unasked
	a, pendingMatch := c.MatchArg(), false
	if a != nil {
		if v, _ := getVar(vars, a); inv.isPending(v) {
			pendingMatch = true
		} else if _, noValue = inv.matchValue(c, a, cl); noValue != nil && asks && len(inv.unsure) == 0 {
			return noValue
		}
	}
	if asks || !whole {
		var stand bool
		if inv.question, stand = inv.confirmText(c, cl, vars); stand {
			inv.unsure = append(inv.unsure, unsureText)
		}
	}
	if (pendingMatch || noValue != nil) && (inv.question != "" || named) {
		inv.unsure = append(inv.unsure, unsureMatch)
	}
	return nil
}

// conditionReads reports whether a confirmation's condition may read one of
// the places a stand-in is at. What a Go function reads cannot be told.
func (inv *invocation) conditionReads(f *commandspec.Confirm, pending [][]string) bool {
	switch {
	case len(pending) == 0:
		return false
	case f.If != nil:
		return true
	}
	return f.When != "" && jqx.MayRead(f.When, pending)
}

// pendingAt are the places of stand-ins in a value: the names of the fields
// that lead to each, up to a list that holds one.
func (inv *invocation) pendingAt(v any, at []string) [][]string {
	var out [][]string
	switch x := v.(type) {
	case map[string]any:
		for _, name := range sortedKeys(x) {
			out = append(out, inv.pendingAt(x[name], append(slices.Clone(at), name))...)
		}
	case []any:
		for _, item := range x {
			if len(inv.pendingAt(item, at)) > 0 {
				return [][]string{at}
			}
		}
	default:
		if inv.isPending(v) {
			return [][]string{at}
		}
	}
	return out
}
