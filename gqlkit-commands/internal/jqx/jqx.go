// Package jqx runs jq expressions (gojq) over decoded JSON.
package jqx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"

	"github.com/itchyny/gojq"
)

// Run gives every result of expr over v, which holds only what gojq takes:
// maps, slices, strings, bools and numbers. A json.Number keeps its digits. It
// stops when ctx ends: an expression may never end itself.
func Run(ctx context.Context, expr string, v any) ([]any, error) {
	return run(ctx, expr, v, reason)
}

// run is Run with what why makes of a failure.
func run(ctx context.Context, expr string, v any, why func(error) error) ([]any, error) {
	code, err := compile(expr)
	if err != nil {
		return nil, err
	}
	var out []any
	for iter := code.RunWithContext(ctx, v); ; {
		r, ok := iter.Next()
		if !ok {
			return out, nil
		}
		failed, isErr := r.(error)
		if !isErr {
			out = append(out, r)
			continue
		}
		var halt *gojq.HaltError
		if errors.As(failed, &halt) && halt.Value() == nil {
			return out, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, why(failed)
	}
}

var (
	// chooses finds what lets a program end otherwise with other values, raises
	// one that raises an error whatever they are.
	chooses = regexp.MustCompile(`\b(if|and|or|select)\b|//`)
	raises  = regexp.MustCompile(`^(\s*\.[\w.]*\s*\|)*\s*error\b`)
	// ofValue is a failure of one value (tonumber of "abc"), where another of
	// its type may do; one of the type has a colon: "cannot be applied to:".
	ofValue = regexp.MustCompile(`applied to "|cannot (divide|modulo)`)
	isNull  = regexp.MustCompile(`(: |and )null\b`)

	errRaised = errors.New("the expression raised an error")
)

// Misfit is why expr fails over v, a made-up answer, and over any other of its
// shape; nil where it works, or where that cannot be told. A null counts only
// where the answer has nulls: else it is an item or a field v happens to lack.
func Misfit(ctx context.Context, expr string, v any, nulls bool) error {
	full := ""
	_, err := run(ctx, expr, v, func(err error) error { full = err.Error(); return reason(err) })
	if err == nil || ctx.Err() != nil || chooses.MatchString(expr) || ofValue.MatchString(full) || !nulls && isNull.MatchString(full) || errors.Is(err, errRaised) && !raises.MatchString(expr) {
		return nil
	}
	return err
}

// Check is whether expr parses and names only functions and formats jq has.
func Check(expr string) error {
	_, err := compile(expr)
	return err
}

// reason is why an expression failed, without the value of the answer that
// gojq quotes: it may be long, or cut in the middle of a secret.
func reason(err error) error {
	var raised gojq.ValueError
	if errors.As(err, &raised) {
		return errRaised
	}
	text, _, _ := strings.Cut(err.Error(), " (")
	text, _, _ = strings.Cut(text, ` "`)
	return errors.New(strings.TrimSuffix(text, ":"))
}

// compiled holds the expressions compiled so far: a table runs each column's
// once per row. The code is read-only, and a program has few of them.
var compiled sync.Map // string to *gojq.Code

func compile(expr string) (*gojq.Code, error) {
	if c, ok := compiled.Load(expr); ok {
		return c.(*gojq.Code), nil
	}
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil, err
	}
	code, err := gojq.Compile(q)
	if err != nil {
		return nil, err
	}
	// gojq finds an unknown @format only when a run comes to it, which is
	// after the request.
	if name := unknownFormat(q); name != "" {
		return nil, fmt.Errorf("format not defined: %s", name)
	}
	compiled.Store(expr, code)
	return code, nil
}

const formats = " @text @json @html @uri @urid @csv @tsv @sh @base64 @base64d "

func unknownFormat(q *gojq.Query) (name string) {
	each(reflect.ValueOf(q), func(x any) {
		if t, is := x.(gojq.Term); is && t.Type == gojq.TermTypeFormat && name == "" && !strings.Contains(formats, " "+t.Format+" ") {
			name = t.Format
		}
	})
	return name
}

// Fields are the names a jq expression reads, as .live and .a.b, in order.
func Fields(expr string) (names []string) {
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil
	}
	each(reflect.ValueOf(q), func(x any) {
		if i, is := x.(gojq.Index); is && i.Name != "" {
			names = append(names, i.Name)
		}
	})
	return names
}

// each calls do for every struct of a parsed expression, the outer ones first.
func each(v reflect.Value, do func(x any)) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			each(v.Elem(), do)
		}
	case reflect.Slice:
		for i := range v.Len() {
			each(v.Index(i), do)
		}
	case reflect.Struct:
		do(v.Interface())
		for i := range v.NumField() {
			each(v.Field(i), do)
		}
	}
}
