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

// HookCtx is what a hook sees. A before hook runs ahead of the app's Send, and
// what it leaves in Variables is what is sent: it may change, add and remove
// them, and set another map. A secret is "[redacted]" unless the hook was
// registered with NeedsSecrets: where it leaves that text, the real value is
// sent; it may remove a secret, and one it writes over is refused (hook_failed,
// nothing sent). Document is for reading, its secrets redacted the same way. An after hook runs on the
// server's answer once its shape was checked: Data may be replaced (fields
// added, dropped or reshaped) and Errors read. A field it adds under a
// secret field's name is masked; a secret it puts under another name shows.
// Without NeedsSecrets it sees no secret there either: each secret field of
// Data (List.Secrets), and each text that holds a secret, is a string
// "[redacted:1]", "[redacted:2]"..., which is the real value again wherever
// the hook leaves it, and Errors hold [redacted] in place of a secret. An
// after hook that fails on an answer the API refused leaves the API's code
// and exit, unless it returns an *Error of its own (Exit).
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
// variables, which are then what the hook left (hiddenVars). A hook without
// NeedsSecrets sees the document and the variables as --dry-run shows them
// (shownDocument, shown).
func (inv *invocation) runBeforeHooks(c *call, vars *map[string]any) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.Before, c.command) {
		hc := &HookCtx{Phase: PhaseBefore, Command: c.command, Document: c.doc, Variables: redactVars(*vars, nil)}
		var hidden *hiddenVars
		if !reg.secrets {
			hc.Document, hc.Variables = inv.shownDocument(c.doc), inv.shown(*vars, c.secretVars)
			hidden = hideVars(*vars, hc.Variables)
		}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		if hidden == nil {
			*vars = redactVars(hc.Variables, nil)
			continue
		}
		*vars = hidden.back(hc.Variables)
		if hidden.wrote {
			return failure(commandspec.CodeHook, commandspec.ExitAPIError, "a before hook wrote over a secret it was not shown (%s); nothing was sent (a hook that sets secrets needs commands.NeedsSecrets)", specText(redacted))
		}
		if hidden.lost {
			return failure(commandspec.CodeHook, commandspec.ExitAPIError, "a before hook left %s where it stands for no secret of the request; nothing was sent (a hook that moves secrets needs commands.NeedsSecrets)", specText(redacted))
		}
	}
	return nil
}

// runAfterHooks runs the after hooks on the answer.
func (inv *invocation) runAfterHooks(c *call, resp *Response) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.After, c.command) {
		hc := &HookCtx{Phase: PhaseAfter, Command: c.command, Document: c.doc, Variables: redactVars(c.vars, nil), Data: resp.Data, Errors: resp.Errors}
		answer := hiddenAnswer{given: resp.Data, shown: resp.Data}
		if !reg.secrets {
			answer = inv.hideAnswer(c, resp.Data)
			hc.Document, hc.Variables = inv.shownDocument(c.doc), inv.shown(c.vars, c.secretVars)
			hc.Data, hc.Errors = bytes.Clone(answer.shown), inv.hideErrors(resp.Errors)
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
