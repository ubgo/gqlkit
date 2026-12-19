// Package jqx runs jq expressions (gojq) over decoded JSON, with named
// variables, and normalises values so gojq accepts them.
package jqx

import (
	"encoding/json"
	"fmt"
	"maps"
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
			if ok := asHalt(e, &halt); ok && halt.Value() == nil {
				return out, nil
			}
			return nil, fmt.Errorf("jq %q: %w", expr, e)
		}
		out = append(out, r)
	}
}

func asHalt(e error, target **gojq.HaltError) bool {
	h, ok := e.(*gojq.HaltError)
	if ok {
		*target = h
	}
	return ok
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

// Normalize turns any Go value into the types gojq accepts (maps, slices,
// float64, json.Number as numbers) by a JSON round trip when needed.
func Normalize(v any) any {
	switch t := v.(type) {
	case nil, bool, string, float64, int:
		return t
	case map[string]any, []any:
		if ok(t) {
			return t
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}

// ok reports whether a decoded value only holds gojq types.
func ok(v any) bool {
	switch t := v.(type) {
	case nil, bool, string, float64, int:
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
