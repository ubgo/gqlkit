package commands

import (
	"encoding/json"
	"errors"
	"path"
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
// as they are unless it was registered with NeedsSecrets). An after hook runs on
// the answer: Data may be replaced and Errors read.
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

func globMatch(glob, name string) bool {
	if glob == "*" {
		return true
	}
	ok, _ := path.Match(glob, name)
	return ok
}

// runBeforeHooks runs the before hooks of a call on a copy of its
// variables and keeps their changes, except to a secret the hook did not
// see (it got [redacted]): that one keeps its real value, at the top level
// or inside an input object.
func (inv *invocation) runBeforeHooks(c *call, vars *map[string]any) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.Before, c.command) {
		hidden := c.secretVars
		if reg.secrets {
			hidden = nil
		}
		hc := &HookCtx{Phase: PhaseBefore, Command: c.command, Document: c.doc, Variables: redactVars(*vars, hidden)}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		next := redactVars(*vars, nil)
		for k, x := range hc.Variables {
			next[k] = output.Clone(x)
		}
		for name := range hidden {
			from, key, given := varAt(*vars, name)
			to, _, there := varAt(next, name)
			switch {
			case given && there:
				to[key] = from[key]
			case there:
				delete(to, key) // the hook made up a secret nobody gave
			}
		}
		*vars = next
	}
	return nil
}

// runAfterHooks runs the after hooks on the answer.
func (inv *invocation) runAfterHooks(c *call, resp *Response) error {
	for _, reg := range inv.hooksFor(inv.list.Hooks.After, c.command) {
		hc := &HookCtx{Phase: PhaseAfter, Command: c.command, Document: c.doc, Variables: redactVars(c.vars, c.secretVars), Data: resp.Data, Errors: resp.Errors}
		if reg.secrets {
			hc.Variables = redactVars(c.vars, nil)
		}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		resp.Data = hc.Data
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
	return &Error{Code: commandspec.CodeHook, Message: err.Error(), Exit: commandspec.ExitAPIError}
}
