package commands

import (
	"encoding/json"
	"net/http"
	"path"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Phase is when a hook runs.
type Phase int

// Hook phases.
const (
	Before Phase = iota + 1
	After
)

// HookCtx is what a hook sees. Variables are a redacted copy unless the
// hook was registered with NeedsSecrets; Headers never hold the auth
// header. Changes to Variables (other than redacted ones) and Headers are
// sent; on After, Data may be replaced and Errors read.
type HookCtx struct {
	Phase     Phase
	Command   string
	Document  string
	Variables map[string]any
	Headers   http.Header
	Data      json.RawMessage
	Errors    []GraphQLError
	inv       *invocation
}

// GraphQLError is one error of an answer, as a hook sees it.
type GraphQLError struct {
	Message    string         `json:"message"`
	Path       []any          `json:"path,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
}

// Profile is the current profile's fields (never the token).
func (h *HookCtx) Profile() Profile {
	f, _ := h.inv.profileFields()
	name, _, _ := h.inv.resolveProfile()
	return Profile{Name: name, fields: f}
}

// Profile is a saved profile's name and fields.
type Profile struct {
	Name   string
	fields map[string]string
}

// Field returns a profile field, "" when unset.
func (p Profile) Field(name string) string { return p.fields[name] }

// Host is the profile's saved host.
func (p Profile) Host() string { return p.fields[hostField] }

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
// variables and the headers; non-redacted variable changes are kept.
func (inv *invocation) runBeforeHooks(c *call, h http.Header, vars *map[string]any) error {
	hooks := inv.hooksFor(inv.list.Hooks.Before, c.command)
	if len(hooks) == 0 {
		return nil
	}
	authHeader := inv.list.Auth.Header
	auth := h.Get(authHeader)
	for _, reg := range hooks {
		shown := h.Clone()
		shown.Del(authHeader)
		v := redactVars(*vars, c.secretVars)
		if reg.secrets {
			v = redactVars(*vars, nil)
		}
		hc := &HookCtx{Phase: Before, Command: c.command, Document: c.doc, Variables: v, Headers: shown, inv: inv}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		for k, x := range hc.Variables {
			if !reg.secrets && c.secretVars[k] {
				continue
			}
			if *vars == nil {
				*vars = map[string]any{}
			}
			(*vars)[k] = x
		}
		for k := range h {
			delete(h, k)
		}
		for k, vs := range hc.Headers {
			h[k] = vs
		}
		if auth != "" {
			h.Set(authHeader, auth)
		}
	}
	return nil
}

// runAfterHooks runs the after hooks on the answer.
func (inv *invocation) runAfterHooks(c *call, ans *answer) error {
	hooks := inv.hooksFor(inv.list.Hooks.After, c.command)
	for _, reg := range hooks {
		errs := make([]GraphQLError, len(ans.errors))
		for i, e := range ans.errors {
			errs[i] = GraphQLError(e)
		}
		hc := &HookCtx{Phase: After, Command: c.command, Document: c.doc, Variables: redactVars(c.vars, c.secretVars), Data: ans.data, Errors: errs, inv: inv}
		if reg.secrets {
			hc.Variables = redactVars(c.vars, nil)
		}
		if err := reg.fn(hc); err != nil {
			return hookError(err)
		}
		ans.data = hc.Data
	}
	return nil
}

// hookError gives a hook's failure exit 1 unless it returned an *Error.
func hookError(err error) error {
	if _, ok := err.(*Error); ok {
		return err
	}
	return &Error{Code: CodeHook, Message: err.Error(), Exit: commandspec.ExitAPIError}
}
