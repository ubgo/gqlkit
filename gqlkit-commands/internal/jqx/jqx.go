// Package jqx runs jq expressions (gojq) over decoded JSON.
package jqx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/itchyny/gojq"
)

// Run gives every result of expr over v, which holds only what gojq takes:
// maps, slices, strings, bools and numbers. A json.Number keeps its digits. It
// stops when ctx ends: an expression may never end itself.
func Run(ctx context.Context, expr string, v any) ([]any, error) {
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
		return nil, reason(failed)
	}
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
		return errors.New("the expression raised an error")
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
	if name := unknownFormat(reflect.ValueOf(q)); name != "" {
		return nil, fmt.Errorf("format not defined: %s", name)
	}
	compiled.Store(expr, code)
	return code, nil
}

const formats = " @text @json @html @uri @urid @csv @tsv @sh @base64 @base64d "

func unknownFormat(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return unknownFormat(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			if name := unknownFormat(v.Index(i)); name != "" {
				return name
			}
		}
	case reflect.Struct:
		if t, is := v.Interface().(gojq.Term); is && t.Type == gojq.TermTypeFormat && !strings.Contains(formats, " "+t.Format+" ") {
			return t.Format
		}
		for i := range v.NumField() {
			if name := unknownFormat(v.Field(i)); name != "" {
				return name
			}
		}
	}
	return ""
}

// Fields are the names a jq expression reads, as .live and .a.b, in order.
func Fields(expr string) []string {
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil
	}
	var names []string
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if x, is := v.Interface().(gojq.Index); is && x.Name != "" {
				names = append(names, x.Name)
			}
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(q))
	return names
}
