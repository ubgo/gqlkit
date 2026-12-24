// Package jqx runs jq expressions (gojq) over decoded JSON, with named
// variables, and normalises values so gojq accepts them.
package jqx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"sync"

	"github.com/itchyny/gojq"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// Run evaluates expr over v with the given $variables and returns every
// result.
func Run(expr string, v any, vars map[string]any) ([]any, error) {
	return RunContext(context.Background(), expr, v, vars)
}

// RunContext is Run until ctx ends: an expression may never end itself.
func RunContext(ctx context.Context, expr string, v any, vars map[string]any) ([]any, error) {
	names := slices.Sorted(maps.Keys(vars))
	values := make([]any, len(names))
	for i, n := range names {
		values[i] = Normalize(vars[n])
	}
	code, err := compile(expr, names)
	if err != nil {
		return nil, err
	}
	iter := code.RunWithContext(ctx, Normalize(v), values...)
	var out []any
	for {
		r, ok := iter.Next()
		if !ok {
			return out, nil
		}
		if e, isErr := r.(error); isErr {
			var halt *gojq.HaltError
			if errors.As(e, &halt) && halt.Value() == nil {
				return out, nil
			}
			return nil, &Error{Expr: expr, Err: e}
		}
		out = append(out, r)
	}
}

// Error is a jq expression that does not parse, compile or run. Its Error
// names the expression and gojq's reason, for the app's own expressions
// (a column path, a value's Pick) at Mount and in tests; gojq's reason
// may quote a value of the data, so a run's error line never shows it:
// the runner's error stage says why from Parse, Raised and Err.
type Error struct {
	Expr string
	Err  error
}

func (e *Error) Error() string { return fmt.Sprintf("jq %q: %v", e.Expr, e.Err) }

func (e *Error) Unwrap() error { return e.Err }

// Parse reports whether the expression parsed; when it did not, at is
// the character where it stopped and token says whether it stopped at a
// token (else at its end: "unexpected EOF", an unterminated string).
func (e *Error) Parse() (parsed bool, at int, token bool) {
	var parse *gojq.ParseError
	if !errors.As(e.Err, &parse) {
		return true, 0, false
	}
	return false, parse.Offset, parse.Token != ""
}

// Raised reports whether the expression raised the error itself (error,
// halt_error): its message is a value of the expression or the data.
func (e *Error) Raised() bool {
	var raised gojq.ValueError
	return errors.As(e.Err, &raised)
}

// compiled holds every expression compiled so far, by its variables' names
// and its text. A table runs each column's path once per row, and parsing
// costs far more than running. The code is read-only once compiled, and a
// process only ever sees the few expressions of its command list.
var compiled sync.Map // string to *gojq.Code

// compile parses and compiles expr with the given variable names, once.
func compile(expr string, names []string) (*gojq.Code, error) {
	key := strings.Join(names, " ") + "\x00" + expr
	if c, ok := compiled.Load(key); ok {
		return c.(*gojq.Code), nil
	}
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil, &Error{Expr: expr, Err: err}
	}
	dollar := make([]string, len(names))
	for i, n := range names {
		dollar[i] = "$" + n
	}
	code, err := jqshape.Compile(q, dollar)
	if err != nil {
		return nil, &Error{Expr: expr, Err: err}
	}
	compiled.Store(key, code)
	return code, nil
}

// One evaluates expr and returns its single result; ok is false when it
// yields nothing, more than one value, or null.
func One(expr string, v any, vars map[string]any) (any, bool, error) {
	x, results, err := Only(expr, v, vars)
	return x, x != nil && results == 1, err
}

// Only is One for a caller that must tell several results from none: x is
// the single result (nil for null), or nil with how many there were.
func Only(expr string, v any, vars map[string]any) (x any, results int, err error) {
	out, err := Run(expr, v, vars)
	if len(out) != 1 {
		return nil, len(out), err
	}
	return out[0], 1, err
}

// Any reads expr as a condition: true when any of its results is true as
// jq says it (Truthy), false when none is or it yields nothing. One that
// fails is an error, also after a result: a guard that cannot be worked out
// is neither yes nor no.
func Any(expr string, v any, vars map[string]any) (bool, error) {
	out, err := Run(expr, v, vars)
	return err == nil && slices.ContainsFunc(out, Truthy), err
}

// Truthy is jq truthiness: everything but false and null.
func Truthy(v any) bool {
	return v != nil && v != false
}

// Check reports whether expr is valid jq that uses no $variables but vars,
// without running it.
func Check(expr string, vars ...string) error {
	_, err := compile(expr, slices.Sorted(slices.Values(vars)))
	return err
}

// Normalize turns any Go value into the types gojq accepts (maps, slices,
// strings, bools and numbers) by a JSON round trip when needed.
func Normalize(v any) any {
	if ok(v) {
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return v
	}
	return numbers(out)
}

// numbers replaces the json.Numbers of a decoded value, in place.
func numbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		return Number(t)
	case map[string]any:
		for k, x := range t {
			t[k] = numbers(x)
		}
	case []any:
		for i, x := range t {
			t[i] = numbers(x)
		}
	}
	return v
}

// Number is a JSON number as jq and column functions take it: a float64,
// except a whole number a float64 would round (an id above 2^53), which is
// an int or *big.Int.
func Number(n json.Number) any {
	f, err := n.Float64()
	if err != nil {
		return n.String()
	}
	i, whole := new(big.Int).SetString(n.String(), 10)
	if !whole || i.IsInt64() && i.Int64() >= -MaxExact && i.Int64() <= MaxExact {
		return f
	}
	if i.IsInt64() {
		return int(i.Int64())
	}
	return i
}

// MaxExact is the largest whole number up to which a float64 holds every
// one.
const MaxExact = 1 << 53

// ok reports whether a decoded value only holds gojq types.
func ok(v any) bool {
	switch t := v.(type) {
	case nil, bool, string, float64, int, *big.Int, json.Number:
		// gojq reads a json.Number as a number and gives a path's value
		// back as it came, so an answer's digits survive --jq.
		return true
	case map[string]any:
		for _, x := range t {
			if !ok(x) {
				return false
			}
		}
		return true
	case []any:
		for _, x := range t {
			if !ok(x) {
				return false
			}
		}
		return true
	}
	return false
}
