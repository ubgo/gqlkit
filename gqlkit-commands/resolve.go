package commands

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// canResolve reports whether every value a resolver uses can be found
// without failing (for an optional resolved argument).
func (inv *invocation) canResolve(key string) bool {
	b := inv.list.Arguments[key]
	if b == nil || b.Resolve == nil {
		return false
	}
	for _, u := range b.Resolve.Uses {
		rv, err := inv.value(u, false)
		if err != nil || !rv.set {
			return false
		}
	}
	return true
}

// resolve runs a resolver (cached per run unless cache is "none") and
// returns the argument's value. In a dry run it records the lookup and
// returns a placeholder.
func (inv *invocation) resolve(key string) (any, error) {
	b := inv.list.Arguments[key]
	if b == nil || b.Resolve == nil {
		return nil, fmt.Errorf("no resolver %q in the command list", key)
	}
	r := b.Resolve
	if x, ok := inv.resolved[key]; ok && r.Cache != commandspec.CacheNone {
		return x, nil
	}
	uses := map[string]any{}
	for _, u := range r.Uses {
		rv, err := inv.value(u, true)
		if err != nil {
			return nil, err
		}
		uses[u] = rv.str()
	}
	vars, err := inv.docVars(r.Query, uses)
	if err != nil {
		return nil, err
	}
	if inv.g.dryRun {
		inv.lookups = append(inv.lookups, map[string]any{"resolve": key, "document": r.Query, "variables": vars})
		return "$resolved:" + key, nil
	}
	ans, err := inv.send(&call{command: "resolve " + key, kind: commandspec.KindQuery, doc: r.Query, vars: vars})
	if err != nil {
		return nil, err
	}
	var data any
	if err := json.Unmarshal(ans.Data, &data); err != nil {
		return nil, err
	}
	res, err := jqx.Run(r.Pick, data, uses)
	if err != nil {
		return nil, err
	}
	if len(res) != 1 || res[0] == nil {
		msg := r.NotFound
		if msg == "" {
			msg = fmt.Sprintf("nothing found for %s", key)
		}
		return nil, &Error{Code: commandspec.CodeNotFound, Message: fill(msg, uses), Exit: commandspec.ExitNotFound}
	}
	inv.resolved[key] = res[0]
	return res[0], nil
}

// docVars returns the variables a document declares, filled from the
// given map, else from resolved values of the same name.
func (inv *invocation) docVars(doc string, from map[string]any) (map[string]any, error) {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil, fmt.Errorf("lookup document: %w", err)
	}
	vars := map[string]any{}
	for _, op := range q.Operations {
		for _, vd := range op.VariableDefinitions {
			if x, ok := from[vd.Variable]; ok {
				vars[vd.Variable] = x
				continue
			}
			if _, isValue := inv.list.Values[vd.Variable]; isValue {
				rv, err := inv.value(vd.Variable, vd.Type.NonNull)
				if err != nil {
					return nil, err
				}
				if rv.set {
					vars[vd.Variable] = rv.str()
				}
			}
		}
	}
	return vars, nil
}

// placeholder matches {name} in messages.
var placeholder = regexp.MustCompile(`\{[A-Za-z0-9_:.-]+\}`)

// fill replaces {name} placeholders from vars.
func fill(msg string, vars map[string]any) string {
	return placeholder.ReplaceAllStringFunc(msg, func(m string) string {
		if x, ok := vars[m[1:len(m)-1]]; ok {
			return fmt.Sprint(x)
		}
		return m
	})
}
