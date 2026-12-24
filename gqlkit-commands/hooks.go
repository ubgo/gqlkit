package commands

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Phase is when a hook runs.
type Phase int

// Hook phases.
const (
	PhaseBefore Phase = iota + 1
	PhaseAfter
)

// HookCtx is what a hook sees. A before hook runs ahead of the app's Send: what
// it leaves in Variables is what is sent. A secret shows as [redacted] (a
// second one as [redacted:2]) unless the hook was registered with
// NeedsSecrets: it may leave, move, copy or remove that text, and the real
// value is sent where it stands; one it writes over is refused (hook_failed,
// nothing sent). Document is for
// reading, its secrets redacted the same way: marked arguments, what
// ReadSecret read or MarkSecret named, and the secrets of earlier answers;
// a text or a key that holds one is hidden whole. An after hook runs on the
// server's answer once its shape was checked: Data (null where the answer has
// none) may be replaced (fields added, dropped or reshaped) and Errors read. A field it adds under a
// secret field's name is masked; a secret it puts under another name shows.
// Without NeedsSecrets it sees no secret there either: each secret field of
// Data (List.Secrets), and each text that holds a secret, is a string
// "[redacted:1]", "[redacted:2]"..., which is the real value again wherever
// the hook leaves it (a longer text it makes with one prints masked whole
// unless the run shows secrets), and Errors hold [redacted] in place of a
// secret. An after hook that fails on an answer the API refused leaves the
// API's code and exit, unless it returns an *Error of its own (Exit).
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
// variables, which are then what the hook left, with the real value of each
// secret it did not see where it left its mark (hiddenVars.back). A hook without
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
		next := copyVars(hc.Variables)
		if hidden != nil {
			var err error
			if next, err = hidden.back(hc.Variables); err != nil {
				return err
			}
		}
		*vars = next
		inv.seen.secretVars(next, c.secretVars) // one the hook gave: no later hook sees it
	}
	return nil
}

// noData is what an after hook gets of an answer without data: JSON all the
// same, so a hook that decodes Data does not fail on every refused request.
const noData = "null"

// runAfterHooks runs the after hooks on the answer.
func (inv *invocation) runAfterHooks(c *call, resp *Response) error {
	if len(bytes.TrimSpace(resp.Data)) == 0 {
		resp.Data = json.RawMessage(noData)
		defer func() {
			if string(resp.Data) == noData {
				resp.Data = nil
			}
		}()
	}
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
			return verdictOf(hookError(err))
		}
		resp.Data = answer.back(hc.Data, inv.joined.add)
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
