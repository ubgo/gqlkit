package commandgen

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Required input objects that reach one type twice (a diamond: T0 holds
// T1 as a and as b, T1 holds T2 twice...) made Arg.Needs list every path,
// 2^depth of them, and the secret-field hints walked every path too: a
// fuzzed schema ran the generator out of memory. Both walks stay small
// and generation quick however the types nest.
//
// The walk also enters optional objects and list items (B4), which add no
// path of their own: diamonds of them, and a type that holds itself
// through a list, stay bounded too.
func TestNeedsOfNestedDiamondsStaySmall(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"T%d!", "T%d", "[T%d!]", "[[T%d]!]!"} {
		for _, leaf := range []string{"String!", "String"} {
			t.Run(field+" "+leaf, func(t *testing.T) {
				t.Parallel()
				needsStaySmall(t, field, leaf)
			})
		}
	}
}

func needsStaySmall(t *testing.T, field, leaf string) {
	const depth = 40
	var b strings.Builder
	for i := range depth {
		ft := fmt.Sprintf(field, i+1)
		fmt.Fprintf(&b, "input T%d { a: %s b: %s self: [T%d!] }\n", i, ft, ft, i)
	}
	fmt.Fprintf(&b, "input T%d { x: %s }\n", depth, leaf)
	b.WriteString("type Thing { id: ID! }\ntype Query { thing: Thing }\ntype Mutation { make(input: T0!): Thing! }\n")
	start := time.Now()
	res, err := genWith(t, b.String(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("generation took %s", d)
	}
	for _, c := range res.Model.Commands {
		for _, a := range c.Args {
			if len(a.Needs) > maxInputPaths {
				t.Errorf("%s: %s needs %d paths, more than %d", c.Name, a.Name, len(a.Needs), maxInputPaths)
			}
		}
	}
}
