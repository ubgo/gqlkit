package jqx

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestRun(t *testing.T) {
	t.Parallel()
	doc := map[string]any{"a": []any{1.0, 2.0}, "s": "x", "n": nil}
	for _, tc := range []struct {
		expr string
		vars map[string]any
		want []any
		err  string
	}{
		{expr: ".", want: []any{doc}},
		{expr: ".a[]", want: []any{1.0, 2.0}},
		{expr: ".missing", want: []any{nil}},
		{expr: "empty", want: nil},
		{expr: ".s + $b + $a", vars: map[string]any{"a": "1", "b": "2"}, want: []any{"x21"}},
		{expr: ".a[], halt", want: []any{1.0, 2.0}},
		{expr: ".[", err: `jq ".[": `},
		{expr: "$nope", err: "variable not defined: $nope"},
		{expr: ".s.x", err: `jq ".s.x": `},
	} {
		got, err := Run(tc.expr, doc, tc.vars)
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: err = %v, want %q", tc.expr, err, tc.err)
			}
		case err != nil || !reflect.DeepEqual(got, tc.want):
			t.Errorf("%s = %v, %v; want %v", tc.expr, got, err, tc.want)
		}
	}
}

func TestOne(t *testing.T) {
	t.Parallel()
	for expr, want := range map[string]any{".a": "x", ".b": nil, ".a, .a": nil, "empty": nil, ".c": false} {
		got, ok, err := One(expr, map[string]any{"a": "x", "c": false}, nil)
		if err != nil || got != want || ok != (want != nil) {
			t.Errorf("One(%s) = %v, %v, %v; want %v", expr, got, ok, err, want)
		}
	}
	if Truthy(nil) || Truthy(false) || !Truthy(0.0) || !Truthy("") {
		t.Error("only null and false are not truthy")
	}
}

// TestCompiledOnce: the same text with other variables is other code, and
// one compiled expression serves several goroutines.
func TestCompiledOnce(t *testing.T) {
	t.Parallel()
	const expr = "$x // .x"
	if err := Check(expr); err == nil {
		t.Error("an undefined variable passed")
	}
	if err := Check(expr, "y", "x"); err != nil {
		t.Error(err)
	}
	a, _ := compile(expr, []string{"x"})
	b, _ := compile(expr, []string{"x"})
	if a == nil || a != b {
		t.Error("compiled twice")
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			got, _, err := One(expr, nil, map[string]any{"x": fmt.Sprint(i)})
			if err != nil || got != fmt.Sprint(i) {
				t.Errorf("goroutine %d got %v, %v", i, got, err)
			}
		})
	}
	wg.Wait()
}

func TestNumber(t *testing.T) {
	t.Parallel()
	huge, _ := new(big.Int).SetString("92233720368547758070", 10)
	for in, want := range map[string]any{
		"0": 0.0, "-3": -3.0, "1.5": 1.5, "9007199254740992": 9007199254740992.0,
		"9007199254740993": 9007199254740993, "-9007199254740993": -9007199254740993,
		"92233720368547758070": huge,
	} {
		if got := Number(json.Number(in)); !reflect.DeepEqual(got, want) {
			t.Errorf("Number(%s) = %T %v, want %T %v", in, got, got, want, want)
		}
	}
	type row struct {
		ID int64 `json:"id"`
	}
	got := Normalize([]row{{9007199254740993}, {1}})
	if want := []any{map[string]any{"id": 9007199254740993}, map[string]any{"id": 1.0}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Normalize = %v, want %v", got, want)
	}
}

// TestRunErrorsHoldNoValue (C2): an expression that fails over a value
// says what failed and the value's kind, never the value, in Error and in
// Safe: gojq quotes it after a colon, in parentheses, quoted, or bare
// after "to".
func TestRunErrorsHoldNoValue(t *testing.T) {
	t.Parallel()
	in := map[string]any{"s": "zq-sent-s", "num": "73195731", "n": float64(73195732), "o": map[string]any{"s": "zq-sent-o"}, "l": []any{"zq-sent-l", "73195733"}, "t": true}
	for expr, want := range map[string]string{
		".s | tonumber":              "tonumber cannot be applied to: string (details not shown)",
		".s.y":                       "expected an object but got: string (details not shown)",
		".l.y":                       "expected an object but got: array (details not shown)",
		".s | keys":                  "keys cannot be applied to: string (details not shown)",
		".s + 1":                     "cannot add: string (details not shown)",
		".n / 0":                     "cannot divide number (details not shown)",
		".s | .[]":                   "cannot iterate over: string (details not shown)",
		". as $x | .s | split($x.n)": "split cannot be applied to: number (details not shown)",
		".s | fromjson":              "fromjson cannot be applied to: string (details not shown)",
		"error(.s)":                  "the expression raised an error (not shown: it may hold a value)",
		".s | halt_error":            "the expression raised an error (not shown: it may hold a value)",
		"{(.n): 1}":                  "expected a string for object key but got: number (details not shown)",
		".t | ascii_downcase":        "ascii_downcase cannot be applied to: boolean (details not shown)",
		".o | implode":               "implode cannot be applied to: object (details not shown)",
		".s * 1e12":                  "repeat string result too large: string (details not shown)",
		"[.l[] | tonumber]":          "tonumber cannot be applied to: string (details not shown)",
	} {
		_, err := Run(expr, in, nil)
		var je *Error
		if !errors.As(err, &je) {
			t.Fatalf("%s: %v", expr, err)
		}
		if got := je.Safe(); got != want {
			t.Errorf("%s: Safe %q, want %q", expr, got, want)
		}
		if full := je.Error(); strings.Contains(full, "zq-sent") || strings.Contains(full, "7319573") || !strings.Contains(full, want) {
			t.Errorf("%s: Error %q", expr, full)
		}
	}
}

// TestValueFreeKeepsPlainText: a reason with no value stays whole.
func TestValueFreeKeepsPlainText(t *testing.T) {
	t.Parallel()
	for _, msg := range []string{"length mismatch", "too many variable values provided", "expected an array of 8 numbers"} {
		if got := ValueFree(msg); got != msg {
			t.Errorf("%q became %q", msg, got)
		}
	}
}
