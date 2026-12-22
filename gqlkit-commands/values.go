package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// Where a value came from (Ctx.Value and describe).
const (
	ValueFromFlag     = "flag"
	ValueFromApp      = "app"
	ValueFromDefault  = "default"
	ValueFromFallback = "fallback"
)

// placeholder matches {name} in messages.
var placeholder = regexp.MustCompile(`\{[A-Za-z0-9_:.-]+\}`)

// resolvedValue is a value with its source; set is false when missing.
type resolvedValue struct {
	v      string
	source string
	set    bool
	// pending is set in a dry run when the value would come from a lookup.
	pending bool
}

func (r resolvedValue) str() string {
	if r.pending {
		return "$fallback"
	}
	return r.v
}

// flagSource reads the value flags given on this command (set by runEntry).
type flagSource interface {
	valueFlag(flag string) (string, bool)
}

// value resolves a named value: its flag, the app's Value, its default,
// its fallback query. With required, a missing value is exit 2
// naming every source tried.
func (inv *invocation) value(name string, required bool) (resolvedValue, error) {
	if rv, ok := inv.values[name]; ok && (rv.set || !required) {
		return rv, nil
	}
	v := inv.list.Values[name]
	if v == nil {
		return resolvedValue{}, fmt.Errorf("unknown value %q", name)
	}
	var tried []string
	set := func(val, src string) (resolvedValue, error) {
		rv := resolvedValue{v: val, source: src, set: true}
		inv.values[name] = rv
		return rv, nil
	}
	if f := commandspec.OrDefault(v.Flag, ""); f != "" {
		tried = append(tried, "--"+f)
		if inv.flags != nil {
			if s, ok := inv.flags.valueFlag(f); ok && s != "" {
				return set(s, ValueFromFlag)
			}
		}
	}
	if inv.app.opts.Value != nil {
		tried = append(tried, "the app's settings")
		s, ok, err := inv.app.opts.Value(context.WithValue(inv.ctx, queryKey{}, &queryScope{inv: inv, value: name}), inv.cmd, name)
		switch {
		case errors.Is(err, ErrDryRun):
			// The app looked it up with Query: listed, not sent.
			return set("$lookup:"+name, ValueFromApp)
		case err != nil:
			return resolvedValue{}, err
		case ok && s != "":
			return set(s, ValueFromApp)
		}
	}
	if v.Default != nil {
		return set(*v.Default, ValueFromDefault)
	}
	if v.Fallback != nil && required {
		tried = append(tried, "a lookup")
		if inv.g.dryRun {
			inv.lookups = append(inv.lookups, map[string]any{"fallback": name, "document": v.Fallback.Query})
			rv := resolvedValue{source: ValueFromFallback, set: true, pending: true}
			inv.values[name] = rv
			return rv, nil
		}
		s, ok, err := inv.runFallback(v.Fallback)
		if err != nil {
			return resolvedValue{}, err
		}
		if ok {
			return set(s, ValueFromFallback)
		}
	}
	rv := resolvedValue{}
	inv.values[name] = rv
	if required {
		return rv, usage("%s is not set; give it with %s", name, strings.Join(tried, ", or "))
	}
	return rv, nil
}

// scalarString renders a jq result as a value string.
func scalarString(x any) string {
	switch t := x.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64, bool, json.Number:
		return fmt.Sprint(t)
	}
	return ""
}

// valueVars is every value already resolved, for $vars in jq and
// {placeholders} in messages.
func (inv *invocation) valueVars() map[string]any {
	out := map[string]any{}
	for k, rv := range inv.values {
		if rv.set {
			out[k] = rv.str()
		}
	}
	return out
}

// runFallback runs a value's lookup query; ok is false unless pick yields
// exactly one value.
func (inv *invocation) runFallback(fb *commandspec.Fallback) (string, bool, error) {
	vars, err := inv.docVars(fb.Query, nil)
	if err != nil {
		return "", false, err
	}
	data, err := inv.lookup(fb.Query, vars)
	if err != nil {
		return "", false, err
	}
	x, ok, err := jqx.One(fb.Pick, data, inv.valueVars())
	if err != nil || !ok {
		return "", false, err
	}
	s := scalarString(x)
	return s, s != "", nil
}

// lookup sends a value's lookup query once per run for each document and
// variables: values whose fallbacks share a query (the key's workspace,
// project and environment from one currentAccessKey) cost one request.
func (inv *invocation) lookup(doc string, vars map[string]any) (any, error) {
	vb, err := json.Marshal(vars)
	if err != nil {
		return nil, err
	}
	key := doc + "\x00" + string(vb)
	if data, ok := inv.answers[key]; ok {
		return data, nil
	}
	ans, err := inv.send(&call{command: "lookup", kind: commandspec.KindQuery, doc: doc, vars: vars})
	if err != nil {
		return nil, err
	}
	var data any
	if err := json.Unmarshal(ans.Data, &data); err != nil {
		return nil, err
	}
	inv.answers[key] = data
	return data, nil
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

// fill replaces {name} placeholders from vars.
func fill(msg string, vars map[string]any) string {
	return placeholder.ReplaceAllStringFunc(msg, func(m string) string {
		if x, ok := vars[m[1:len(m)-1]]; ok {
			return fmt.Sprint(x)
		}
		return m
	})
}

// ErrDryRun is what Query returns in a dry run: the lookup is listed under
// "lookups" and not sent. Options.Value returns it as it is.
var ErrDryRun = errors.New("gqlkit-commands: dry run: the lookup is listed, not sent")

// queryKey carries the run into the context Options.Value gets.
type queryKey struct{}

// queryScope is the run and the value being asked for.
type queryScope struct {
	inv   *invocation
	value string
}

// Query sends a lookup from inside Options.Value through the runner: the
// app's Send (with the running command), the before and after hooks, the
// error mapping (a GraphQL error comes back as a *Error with its mapped
// exit code) and one request per document and variables per run, shared
// with the list's own fallbacks. It returns the answer's data object. In
// a dry run it sends nothing and returns ErrDryRun. ctx must be the one
// the runner handed to Value.
func Query(ctx context.Context, document string, vars map[string]any) (json.RawMessage, error) {
	q, _ := ctx.Value(queryKey{}).(*queryScope)
	if q == nil {
		return nil, errors.New("gqlkit-commands: Query needs the context the runner gives Options.Value")
	}
	if q.inv.g.dryRun {
		q.inv.lookups = append(q.inv.lookups, map[string]any{"value": q.value, "document": document, "variables": nonNil(vars)})
		return nil, ErrDryRun
	}
	data, err := q.inv.lookup(document, nonNil(vars))
	if err != nil {
		return nil, err
	}
	return json.Marshal(data)
}
