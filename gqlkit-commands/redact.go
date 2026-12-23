package commands

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Redaction follows the secret, not the way the request was built. A
// request's variables are shown (--dry-run, the confirmation text, a hook
// without NeedsSecrets) with [redacted] in place of:
//
//   - each secret variable by name (call.secretVars): a generated
//     command's secret argument or input field (Ctx.Call and CallAll
//     too), a variable a document written by hand (api graphql,
//     Ctx.Query, a lookup) passes to a secret argument or input field of
//     the list at any depth (admitRaw), and api graphql's --var-stdin
//     variable;
//   - every value the run knows is secret (read for a secret from stdin
//     or a prompt, Ctx.ReadSecret's answer, a secret variable sent
//     before), wherever it stands in the variables.
//
// The error stage records the same values (send), so no error line
// repeats them either.

// shownRaw is the variables of a document written by hand as --dry-run
// shows them: a lookup the dry run lists but does not send.
func (inv *invocation) shownRaw(doc string, vars map[string]any) map[string]any {
	cl := inv.admitRaw("", "", doc, vars)
	return inv.shown(cl.vars, cl.secretVars)
}

// names are the secret variables as redactVars takes them: a variable
// passed to a secret argument or field ("m"), or the secret fields of a
// variable passed as a whole input object ("in.creds.token").
func (s secretVars) names() map[string]bool {
	out := map[string]bool{}
	for variable, uses := range s {
		for _, u := range uses {
			if u.arg != nil && u.arg.Secret {
				out[variable] = true
			}
			for _, f := range u.fields {
				out[variable+"."+f.Field] = true
			}
		}
	}
	return out
}

// shownVars is vars as --dry-run and a hook without NeedsSecrets see
// them: the secret variables by name (redactVars) and every value the
// run knows is secret replaced. byValue are the places replaced for
// their value, which runBeforeHooks gives back their real value.
func (inv *invocation) shownVars(vars map[string]any, names map[string]bool) (shown map[string]any, byValue [][]any) {
	shown = redactVars(vars, names)
	known := map[string]bool{}
	for _, s := range inv.seen.secrets {
		for _, v := range []string{s, trimNewline(s), strings.TrimSpace(s)} {
			if v != "" && v != redacted {
				known[v] = true
			}
		}
	}
	if len(known) == 0 {
		return shown, nil
	}
	var walk func(v any, at []any) any
	walk = func(v any, at []any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				x[k] = walk(item, append(append([]any{}, at...), k))
			}
		case []any:
			for i, item := range x {
				x[i] = walk(item, append(append([]any{}, at...), i))
			}
		case string:
			if known[x] {
				byValue = append(byValue, at)
				return redacted
			}
		}
		return v
	}
	for k, v := range shown {
		shown[k] = walk(v, []any{k})
	}
	return shown, byValue
}

// shown is shownVars without the places.
func (inv *invocation) shown(vars map[string]any, names map[string]bool) map[string]any {
	out, _ := inv.shownVars(vars, names)
	return out
}

// redactVars copies variables with the secret ones replaced. Keys of
// secret are argument names: "value", or "input.password" inside an input
// object variable, at any depth and in every item of a list on the way.
func redactVars(vars map[string]any, secret map[string]bool) map[string]any {
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		out[k] = output.Clone(v)
	}
	for name := range secret {
		hideAt(out, strings.Split(name, "."))
	}
	return out
}

// hideAt replaces the value at path in v, going into every item of a list
// on the way.
func hideAt(v any, path []string) {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			hideAt(item, path)
		}
	case map[string]any:
		if _, ok := x[path[0]]; !ok {
			return
		}
		if len(path) == 1 {
			x[path[0]] = redacted
			return
		}
		hideAt(x[path[0]], path[1:])
	}
}

// keepHidden gives back, in next (the variables after a before hook), the
// real value of each place hidden from the hook by name: it saw
// [redacted], so what it left there is no change. A secret it made up
// where none was given is dropped.
func keepHidden(given, next any, path []string) {
	if items, ok := next.([]any); ok {
		was, _ := given.([]any)
		for i, item := range items {
			var g any
			if i < len(was) {
				g = was[i]
			}
			keepHidden(g, item, path)
		}
		return
	}
	n, ok := next.(map[string]any)
	if !ok {
		return
	}
	g, _ := given.(map[string]any)
	k := path[0]
	if len(path) > 1 {
		keepHidden(g[k], n[k], path[1:])
		return
	}
	v, wasGiven := g[k]
	_, there := n[k]
	switch {
	case wasGiven && there:
		n[k] = output.Clone(v)
	case !wasGiven:
		delete(n, k)
	}
}

// putBack gives back the real value at one place hidden for its value
// (shownVars), where the hook kept that place.
func putBack(given, next map[string]any, at []any) {
	var g, n any = given, next
	for i, step := range at {
		last := i == len(at)-1
		switch k := step.(type) {
		case string:
			gm, ok1 := g.(map[string]any)
			nm, ok2 := n.(map[string]any)
			if !ok1 || !ok2 {
				return
			}
			if _, there := nm[k]; !there {
				return
			}
			if last {
				nm[k] = output.Clone(gm[k])
				return
			}
			g, n = gm[k], nm[k]
		case int:
			gl, ok1 := g.([]any)
			nl, ok2 := n.([]any)
			if !ok1 || !ok2 || k >= len(gl) || k >= len(nl) {
				return
			}
			if last {
				nl[k] = output.Clone(gl[k])
				return
			}
			g, n = gl[k], nl[k]
		}
	}
}
