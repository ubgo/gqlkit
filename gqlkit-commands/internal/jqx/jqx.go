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

	"github.com/itchyny/gojq"
)

// Run evaluates expr over v with the given $variables and returns every
// result.
func Run(expr string, v any, vars map[string]any) ([]any, error) {
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil, fmt.Errorf("jq %q: %w", expr, err)
	}
	names := slices.Sorted(maps.Keys(vars))
	dollar := make([]string, len(names))
	values := make([]any, len(names))
	for i, n := range names {
		dollar[i] = "$" + n
		values[i] = Normalize(vars[n])
	}
	code, err := gojq.Compile(q, gojq.WithVariables(dollar))
	if err != nil {
		return nil, fmt.Errorf("jq %q: %w", expr, err)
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
			return nil, fmt.Errorf("jq %q: %w", expr, e)
		}
		out = append(out, r)
	}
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

// Check reports whether expr is valid jq, without running it.
func Check(expr string) error {
	q, err := gojq.Parse(expr)
	if err == nil {
		_, err = gojq.Compile(q)
	}
	if err != nil {
		return fmt.Errorf("jq %q: %w", expr, err)
	}
	return nil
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
