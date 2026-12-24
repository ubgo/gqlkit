package commandgen

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The budgets here are of memory asked for, never of time: they are the same
// on a busy machine. Neither test is parallel, so what they count is their own.

// cost is how many bytes one generation asks for.
func cost(t *testing.T, sdl string, hook func(m *Model) error) float64 {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Build(Config{Schema: []string{schema}, Package: "list", InputObjects: InputObjects{Flatten: commandspec.Ptr(2)}}, Hook(named), Hook(hook)); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc - before.TotalAlloc)
}

// K63: each rule about one argument read the whole command again, so a command
// with four times the arguments took sixteen times as long.
func TestManyArguments(t *testing.T) { //nolint:paralleltest // it counts the memory of the process
	const few, many = 250, 1000
	of := func(n int) float64 {
		var args, fields, values strings.Builder
		for i := range n {
			fmt.Fprintf(&args, " a%d: String = \"d%d\"", i, i)
			fmt.Fprintf(&fields, " f%d: Few = LOW", i)
			fmt.Fprintf(&values, " V%d", i)
		}
		// The help of an argument lists its choices, so one argument has many.
		sdl := "enum Few { LOW HIGH } enum Many {" + values.String() + " } input In { many: Many" + fields.String() + " } type Query { wide(" + args.String() + "): Int } type Mutation { deep(in: In!): Int }"
		return cost(t, sdl, func(m *Model) error {
			for _, c := range m.Commands {
				for _, a := range c.Args {
					if a.Name == "a1" || a.Name == "a2" {
						a.Default = "x"
					}
				}
			}
			m.Field("wide").Confirm = &commandspec.Confirm{Message: "Go {a1}?"}
			return nil
		})
	}
	of(few) // what the first generation makes for all
	one, four := of(few), of(many)
	t.Logf("%d arguments take %.1f MB, %d take %.1f MB", few, one/(1<<20), many, four/(1<<20))
	if four/one > 6 {
		t.Errorf("%d arguments cost %.1f times what %d do", many, four/one, few)
	}
}

// G49: types that each hold the next one twice have 2^depth paths, which the
// secret fields and what an argument needs walked one by one.
func TestInputsThatHoldTheNextTwice(t *testing.T) { //nolint:paralleltest // as above
	of := func(depth int) float64 {
		var sdl strings.Builder
		for i := range depth {
			fmt.Fprintf(&sdl, "input I%d { id: ID! left: I%d right: I%d }\n", i, i+1, i+1)
		}
		fmt.Fprintf(&sdl, "input I%d { id: ID! code: String }\ntype Query { q: Int }\ntype Mutation { put(in: I0!): Int last(in: I%d!): Int }", depth, depth)
		return cost(t, sdl.String(), func(m *Model) error {
			m.Field("last").Arg("in.code").Secret = true
			return nil
		})
	}
	of(4)
	few, many := of(6), of(18)
	t.Logf("6 types take %.2f MB, 18 take %.2f MB", few/(1<<20), many/(1<<20))
	if many/few > 6 {
		t.Errorf("three times the types cost %.0f times as much", many/few)
	}
}
