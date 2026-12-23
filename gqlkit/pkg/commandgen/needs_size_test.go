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
func TestNeedsOfNestedDiamondsStaySmall(t *testing.T) {
	t.Parallel()
	const depth = 40
	var b strings.Builder
	for i := range depth {
		fmt.Fprintf(&b, "input T%d { a: T%d! b: T%d! }\n", i, i+1, i+1)
	}
	fmt.Fprintf(&b, "input T%d { x: String! }\n", depth)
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
