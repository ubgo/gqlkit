package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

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
// may change Variables (other than redacted secret ones, which stay
// as they are unless it was registered with NeedsSecrets). Document is for
// reading, its secrets redacted the same way. An after hook runs on the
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
		if matchCommand(r.Commands, command) {
			if h, ok := inv.app.hooks[r.Hook]; ok {
				out = append(out, h)
			}
		}
	}
	return out
}

// matchCommand applies command-name globs; "!glob" excludes. A list with
// only exclusions matches everything else.
func matchCommand(globs []string, name string) bool {
	matched := false
	onlyExcludes := true
	for _, g := range globs {
		if ex, ok := strings.CutPrefix(g, "!"); ok {
			if globMatch(ex, name) {
				return false
			}
			continue
		}
		onlyExcludes = false
		if globMatch(g, name) {
			matched = true
		}
	}
	return matched || (onlyExcludes && len(globs) > 0)
}

func globMatch(glob, name string) bool { return commandspec.GlobMatch(glob, name) }

// runBeforeHooks runs the before hooks of a call on a copy of its
// variables and keeps their changes, except to a secret the hook did not
// see (it got [redacted]): that one keeps its real value, at the top
// level, inside an input object or in a list's items. A hook without
// NeedsSecrets sees the document and the variables as --dry-run shows them
// (shownDocument, shownVars).
func (inv *invocation) runBeforeHooks(c *call, vars *map[string]any) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.Before, c.command) {
		hc := &HookCtx{Phase: PhaseBefore, Command: c.command, Document: c.doc, Variables: redactVars(*vars, nil)}
		var byValue [][]any
		if !reg.secrets {
			hc.Document = inv.shownDocument(c.doc)
			hc.Variables, byValue = inv.shownVars(*vars, c.secretVars)
		}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		next := redactVars(*vars, nil)
		for k, x := range hc.Variables {
			next[k] = output.Clone(x)
		}
		if !reg.secrets {
			for name := range c.secretVars {
				keepHidden(*vars, next, strings.Split(name, "."))
			}
			for _, at := range byValue {
				putBack(*vars, next, at)
			}
		}
		*vars = next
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
