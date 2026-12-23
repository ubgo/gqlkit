// Package jqx runs jq expressions (gojq) over decoded JSON, with named
// variables, and normalises values so gojq accepts them.
package jqx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"sync"

	"github.com/itchyny/gojq"
)

// Run evaluates expr over v with the given $variables and returns every
// result.
func Run(expr string, v any, vars map[string]any) ([]any, error) {
	names := slices.Sorted(maps.Keys(vars))
	values := make([]any, len(names))
	for i, n := range names {
		values[i] = Normalize(vars[n])
	}
	code, err := compile(expr, names)
	if err != nil {
		return nil, err
	}
	iter := code.Run(Normalize(v), values...)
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
// (a column path, a value's Pick); Safe says what went wrong without either.
type Error struct {
	Expr string
	Err  error
}

func (e *Error) Error() string { return fmt.Sprintf("jq %q: %v", e.Expr, e.Err) }

func (e *Error) Unwrap() error { return e.Err }

// Safe is the reason without the expression and without any value: gojq
// quotes the token it stopped at, the name of an unknown function or
// variable, and the value a step could not take ("cannot iterate over:
// string (\"...\")"), any of which may be a secret a person typed or the
// answer held. A parse error keeps its place in the expression.
func (e *Error) Safe() string {
	var parse *gojq.ParseError
	if errors.As(e.Err, &parse) {
		if parse.Token == "" {
			// "unexpected EOF", "unterminated string literal".
			return "not a jq expression: " + e.Err.Error()
		}
		return fmt.Sprintf("not a jq expression: it stops at character %d", parse.Offset)
	}
	var raised gojq.ValueError
	if errors.As(e.Err, &raised) {
		// error(...): the message is a value of the expression or answer.
		return "the expression raised an error (not shown: it may hold a value)"
	}
	msg := e.Err.Error()
	if i := strings.IndexAny(msg, ":("); i >= 0 {
		// gojq puts the name or the value after a colon or in
		// parentheses ("function not defined: f/0", "cannot divide
		// number (1) by: ...").
		msg = strings.TrimSpace(msg[:i]) + " (details not shown)"
	}
	return msg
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
	code, err := gojq.Compile(q, gojq.WithVariables(dollar))
	if err != nil {
		return nil, &Error{Expr: expr, Err: err}
	}
	compiled.Store(key, code)
	return code, nil
}

// One evaluates expr and returns its single result; ok is false when it
// yields nothing, more than one value, or null.
func One(expr string, v any, vars map[string]any) (any, bool, error) {
	out, err := Run(expr, v, vars)
	if err != nil {
		return nil, false, err
	}
	if len(out) != 1 || out[0] == nil {
		return nil, false, nil
	}
	return out[0], true, nil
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
	case nil, bool, string, float64, int, *big.Int:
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
