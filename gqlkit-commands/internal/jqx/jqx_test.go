package jqx

import (
	"encoding/json"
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
	for expr, want := range map[string]bool{".a": true, ".b": false, ".c": false, "empty": false, ".c, .a": true, ".b, .c": false, "0": true, "[]": true} {
		if got, err := Any(expr, map[string]any{"a": "x", "c": false}, nil); err != nil || got != want {
			t.Errorf("Any(%s) = %v, %v; want %v", expr, got, err, want)
		}
	}
	if got, err := Any(`true, error("x")`, nil, nil); got || err == nil {
		t.Errorf("a condition that fails after a result = %v, %v", got, err)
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
