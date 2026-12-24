// Package jqx runs jq expressions (gojq) over decoded JSON.
package jqx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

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
	// makes finds a program that sets a name or makes one nobody can tell.
	makes  = regexp.MustCompile(`entries|setpath|fromjson|\b(capture|match|input|INDEX)|stream|\benv\b|\$ENV|__loc__|[^=!<>]=[^=]|\)[^{,]*:`)
	isNull = regexp.MustCompile(`(: |and )null\b`)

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

// Misspelt is a name expr reads that is none of names and that it does not make
// or write out itself, "" where there is none or nobody can tell.
func Misspelt(expr string, names []any) string {
	q, err := gojq.Parse(expr)
	if err != nil || makes.MatchString(expr) {
		return ""
	}
	known, read := map[any]bool{}, Fields(expr)
	for _, name := range names {
		known[name] = true
	}
	each(reflect.ValueOf(q), func(x any) bool {
		switch x := x.(type) {
		case gojq.String: // has("name"), {"name": 1}
			known[x.Str] = true
		case gojq.ObjectKeyVal:
			if name, variable := strings.CutPrefix(x.Key, "$"); x.Val != nil || variable || name == "" {
				known[name] = true
			} else { // {name} reads it
				read = append(read, name)
			}
		}
		return true
	})
	if i := slices.IndexFunc(read, func(name string) bool { return !known[name] }); i >= 0 {
		return read[i]
	}
	return ""
}

// Check is whether expr parses, names only functions and formats jq has, and
// calls none with arguments that no value makes right: splits(1), test("(").
func Check(ctx context.Context, expr string) (wrong error) {
	if _, err := compile(expr); err != nil {
		return err
	}
	q, _ := gojq.Parse(expr)
	own := map[string]bool{} // functions the expression defines
	each(reflect.ValueOf(q), func(x any) bool {
		switch x := x.(type) {
		case gojq.FuncDef:
			own[x.Name] = true
		case gojq.Term: // in try and before ? it may fail
			return x.Try == nil && !slices.ContainsFunc(x.SuffixList, func(s *gojq.Suffix) bool { return s.Optional })
		case gojq.Func:
			if wrong == nil && (len(x.Args) > 0 || x.Name == "modulemeta") && !own[x.Name] && !slices.ContainsFunc(x.Args, func(a *gojq.Query) bool { return !written.MatchString(a.String()) }) {
				wrong = failsAlways(ctx, x.String())
			}
		}
		return true
	})
	return wrong
}

// written is an argument that is all written out: it reads nothing and calls no
// function.
var written = regexp.MustCompile(`^(?:null|true|false|-?\d[\d.eE+-]*|"(?:[^"\\]|\\[^(])*"|[\[\],\s])+$`)

// failsAlways is why a call fails over a value of every kind, nil when it works
// for one, raises an error of its own or never ends.
func failsAlways(ctx context.Context, call string) error {
	ctx, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	code, err := compile(call)
	if err != nil {
		return nil // it is no function of jq's own
	}
	why := "it fails whatever it is given, so an argument is wrong"
	for _, v := range []any{nil, true, 1, "a", []any{}, map[string]any{}} {
		r, _ := code.RunWithContext(ctx, v).Next()
		failed, isErr := r.(error)
		if !isErr || ctx.Err() != nil || ofValue.MatchString(failed.Error()) || errors.Is(reason(failed), errRaised) {
			return nil
		}
		if strings.Contains(failed.Error(), "regular expression") {
			why = failed.Error()
		}
	}
	return fmt.Errorf("%s: %s", call, why)
}

// quoted are the errors of gojq with the values they quote, and what stays.
var quoted = []struct {
	at *regexp.Regexp
	as string
}{
	{regexp.MustCompile(`(?s)^([@\w]+)\(.* cannot be applied to: (null|boolean|number|string|array|object)\b.*$`), "$1 cannot be applied to: $2 with this argument"},
	{regexp.MustCompile(`(?s)^([@\w]+)(\(.*)? cannot be applied to .*$`), "$1 cannot be applied to this value"},
	{regexp.MustCompile(`(?s)^(cannot \w+:? \w+)(?: \(.*)? (and|by:) (null|boolean|number|string|array|object)\b.*$`), "$1 $2 $3"},
	{regexp.MustCompile(`(?s)^(expected "start" and "end"[^(]*|[^"(]*?):? ["(].*$`), "$1"},
}

// reason is why an expression failed, without the value of the answer that
// gojq quotes: it may be long, or cut in the middle of a secret.
func reason(err error) error {
	var raised gojq.ValueError
	if errors.As(err, &raised) {
		return errRaised
	}
	text := err.Error()
	for _, q := range quoted {
		text = q.at.ReplaceAllString(text, q.as)
	}
	return errors.New(text)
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
	outside := false // gojq asks for the environment where the program reads it
	code, err := gojq.Compile(q, gojq.WithEnvironLoader(func() []string { outside = true; return nil }))
	if err != nil {
		return nil, err
	}
	if outside {
		return nil, errors.New("$ENV and env are not allowed: let the shell put the value into the expression")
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
	each(reflect.ValueOf(q), func(x any) bool {
		if t, is := x.(gojq.Term); is && t.Type == gojq.TermTypeFormat && !strings.Contains(formats, " "+t.Format+" ") {
			name = t.Format
		}
		return name == ""
	})
	return name
}

// Fields are the names a jq expression reads, as .live and .a.b, in order.
func Fields(expr string) (names []string) {
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil
	}
	each(reflect.ValueOf(q), func(x any) bool {
		if i, is := x.(gojq.Index); is && i.Name != "" {
			names = append(names, i.Name)
		}
		return true
	})
	return names
}

// each calls do for every struct of a parsed expression, the outer ones first,
// and for those in it when do says so.
func each(v reflect.Value, do func(x any) bool) {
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
		if do(v.Interface()) {
			for i := range v.NumField() {
				each(v.Field(i), do)
			}
		}
	}
}
