package commands

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Phase is when a hook runs.
type Phase int

// Hook phases.
const (
	PhaseBefore Phase = iota + 1
	PhaseAfter
)

// HookCtx is what a hook sees. A before hook runs ahead of the app's Send: it
// may change Variables, and move or copy the [redacted] a secret shows as (a
// second one is [redacted:2]): the real value is sent there. A secret
// argument itself changes only with NeedsSecrets. Document is for
// reading, its secrets redacted the same way: marked arguments, what
// ReadSecret read or MarkSecret named, and the secrets of earlier answers,
// also inside a text or as a key. An after hook runs on the
// server's answer once its shape was checked: Data may be replaced (fields
// added, dropped or reshaped) and Errors read. A field it adds under a
// secret field's name is masked; a secret it puts under another name shows.
// Without NeedsSecrets it sees no secret there either: each secret field of
// Data (List.Secrets), and each text that holds a secret, is a string
// "[redacted:1]", "[redacted:2]"..., which is the real value again wherever
// the hook leaves it, and Errors hold [redacted] in place of a secret.
type HookCtx struct {
	Phase     Phase
	Command   string
	Document  string
	Variables map[string]any
	Data      json.RawMessage
	Errors    []GraphQLError
}

// hooksFor are the registered hooks switched on for a command in a phase.
func (inv *invocation) hooksFor(refs []commandspec.HookRef, command string) []hookReg {
	var out []hookReg
	for _, r := range refs {
		if commandspec.GlobsMatch(r.Commands, command) {
			if h, ok := inv.app.hooks[r.Hook]; ok {
				out = append(out, h)
			}
		}
	}
	return out
}

// runBeforeHooks runs the before hooks of a call on a copy of its
// variables and keeps their changes, with the real value of each secret the
// hook did not see where it left its mark (hiddenVars.back). A hook without
// NeedsSecrets sees the document and the variables as --dry-run shows them
// (shownDocument, shownVars). Ctrl-C ends the search for secrets too.
func (inv *invocation) runBeforeHooks(c *call, vars *map[string]any) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.Before, c.command) {
		hc := &HookCtx{Phase: PhaseBefore, Command: c.command, Document: c.doc, Variables: copyVars(*vars)}
		var hidden *hiddenVars
		if !reg.secrets && unlessStopped(inv.stops(), func(work *effort) {
			hc.Document = inv.shownDocument(c.doc, work)
			hc.Variables, hidden = inv.shownVars(*vars, c.secretVars, hc.Document, work)
		}) {
			return inv.interrupted()
		}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		next := copyVars(*vars)
		for k, x := range hc.Variables {
			next[k] = output.Clone(x)
		}
		if hidden != nil && !hidden.back(next) {
			return failure(commandspec.CodeHook, commandspec.ExitAPIError, "a before hook left %s in the variables where no secret can be put back; register it with commands.NeedsSecrets", specText(redacted))
		}
		*vars = next
		inv.seen.secretVars(next, c.secretVars) // one the hook gave: no later hook sees it
	}
	return nil
}

// runAfterHooks runs the after hooks on the answer.
func (inv *invocation) runAfterHooks(c *call, resp *Response) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.After, c.command) {
		hc := &HookCtx{Phase: PhaseAfter, Command: c.command, Document: c.doc, Variables: copyVars(c.vars), Data: resp.Data, Errors: resp.Errors}
		answer := hiddenAnswer{given: resp.Data, shown: resp.Data}
		if !reg.secrets && unlessStopped(inv.stops(), func(work *effort) {
			answer = inv.hideAnswer(c, resp.Data, work)
			hc.Document = inv.shownDocument(c.doc, work)
			hc.Variables = inv.shown(c.vars, c.secretVars, work)
			hc.Data, hc.Errors = bytes.Clone(answer.shown), inv.hideErrors(resp.Errors, work)
		}) {
			return inv.interrupted()
		}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		resp.Data = answer.back(hc.Data)
	}
	return nil
}

// hookError gives a hook's failure exit 1 unless it returned an *Error,
// wrapped or not: a hook that adds context with %w keeps its exit code.
func hookError(err error) error {
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	return foreign(commandspec.CodeHook, commandspec.ExitAPIError, err)
}
