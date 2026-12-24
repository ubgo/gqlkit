package jqshape

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itchyny/gojq"
)

// level is an enum's value, whose texts are all known.
func level(name string) *Value {
	return &Value{Kind: Text, Name: name, Type: "Level", Enum: []string{"LOW", "MID", "high"}}
}

// knownShapes are everyShape and those whose values are known whole.
func knownShapes() []shape {
	enum := shape{"enum", level, []any{"LOW", "MID", "high"}}
	enums := shape{"enums", listOf(level), []any{[]any{}, []any{"LOW"}, []any{"high", "MID"}, []any{"MID", "LOW", "high"}}}
	return append(everyShape(), enum, enum.orNull(), enums, enums.orNull())
}

// holds reports whether x is a value v says it can be.
func holds(v *Value, x any) bool {
	if v.fails == nil && v.every != nil {
		return slices.ContainsFunc(v.every, func(v *Value) bool { return holds(v, x) })
	}
	if all := v.all(); all != nil && !slices.ContainsFunc(all, func(a any) bool { return gojq.Compare(a, x) == 0 }) {
		return false
	}
	switch {
	case v.fails != nil:
		return true // over null it may give null (Reads)
	case x == nil:
		// (.id)? is nothing where .id fails, and null over null: neither is true.
		return v.null() || v.MayNull || v.Kind == Unknown || v.Kind == None
	case v.null():
		return false
	case v.Kind == Unknown:
		return !v.Scalar || kindOf(x) != List && kindOf(x) != Object
	case v.Kind == List && v.Elem != nil && kindOf(x) == List:
		return !slices.ContainsFunc(x.([]any), func(x any) bool { return !holds(v.Elem, x) })
	}
	return kindOf(x) == v.Kind
}

// conditions are what a condition is made of beside the calls of a function:
// each comparison, and, or, over a value's parts and what is made of it.
func conditions() []string {
	sides := []string{".", "null", "true", "false", "1", `"LOW"`, `"low"`, `"1"`, "[]", "{}", "tostring", "(. == null)", "not", "length", ".[0]", ".[0:1]", "([.] | .[0])", "(. // false)", "empty", ".[]", ".id", "[.]", "(sort | .[0])", "([2, 1] | sort)", "[1, 2]", `ltrimstr("L")`, `test("LOW")`, `ascii_downcase`}
	var out []string
	for _, a := range sides {
		for _, b := range sides {
			for _, op := range []string{"==", "!=", "<", "<=", ">", ">=", "and", "or", "//"} {
				out = append(out, a+" "+op+" "+b)
			}
		}
		out = append(out, "if "+a+" then . else null end", a+" | not", a+" as $x | $x | not", "[.[]? | select("+a+")]", "try ("+a+") catch false", "IN("+a+", 1)", "any("+a+")", "all("+a+")", "("+a+")?")
	}
	return out
}

// TestAValueIsWhatTheReadingSays (class guard; blind test 8, J78): the kind a
// reading gives a value, null, and all the values it is known by, against
// what jq makes of every answer: each call of every function (TestEveryCallOfJQ)
// and each condition. A condition said never to be true is true on none, and
// one of values known whole that is true on none is said to be.
func TestAValueIsWhatTheReadingSays(t *testing.T) {
	if testing.Short() {
		t.Skip("a matrix of runs: the pass without -short has it")
	}
	calls := builtinCalls(t)
	for i, some := range slices.Collect(slices.Chunk(conditions(), 500)) {
		calls[fmt.Sprintf("condition %d", i)] = some
	}
	for name, texts := range calls {
		if slices.Contains(endless, name) {
			continue
		}
		t.Run(strings.ReplaceAll(name, "/", "|"), func(t *testing.T) {
			t.Parallel()
			said, all := 0, knownShapes() // its own values: jq may write into them
			if len(texts) > 100 {
				all = all[len(everyShape())/2:] // those that may be null, and what is not known
			}
			for _, text := range texts {
				q, err := gojq.Parse(text)
				if err != nil {
					t.Fatalf("%s: %v", text, err)
				}
				code, err := gojq.Compile(q)
				if err != nil {
					continue
				}
				for _, sh := range all {
					if (name == "jn/2" || name == "yn/2") && strings.HasPrefix(sh.name, "n") {
						continue
					}
					in := sh.v("a row")
					out := (&check{either: true, whole: true}).expression(text, in)
					never, asks, fails := NeverTrue(text, in), false, 0
					for _, x := range sh.of {
						got, failed, known := run(code, x)
						if failed || !known {
							fails++
							continue
						}
						for _, g := range got {
							asks = asks || truthy(g)
							if !holds(out, g) && said < 3 {
								said++
								t.Errorf("%s over %s: %v gives %v, which the reading says it is not: %q, null %v, of %v", text, sh.name, x, g, out.Kind, out.MayNull, out.all())
							}
						}
					}
					if never && asks {
						t.Errorf("%s over %s: said never to be true, and it is", text, sh.name)
					}
				}
			}
		})
	}
}
