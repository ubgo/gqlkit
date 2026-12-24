package commandgen

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestConfirmWhenComparesAValueWithItsKind (blind test 8, J32): a
// Confirm.When that compares what a command sends with a value of a kind it
// never is fails generation; it was never true, and the command that should
// ask ran unasked. Every argument type and kind × every kind of literal ×
// each operator, in a pipe, a select and IN × the argument itself, an item
// of a list, a field of an input object, one deeper, and of a list of them.
//
// The older table had text, number, boolean and enum values: an ID and a
// custom scalar were read as unknown, whatever kind the runner sends.
func TestConfirmWhenComparesAValueWithItsKind(t *testing.T) {
	t.Parallel()
	const sdl = `scalar T scalar D scalar N scalar F scalar B scalar J scalar X enum E { A B }
input Deep { v: %[1]s }
input In { v: %[1]s deep: Deep list: [Deep!] }
type Query { ping: Boolean }
type Mutation { drop(v: %[1]s, items: [%[1]s!], in: In): Boolean! }`
	scalars := map[string]string{
		"T": commandspec.ArgTime, "D": commandspec.ArgDate, "N": commandspec.ArgInt, "F": commandspec.ArgFloat, "B": commandspec.ArgBool, "J": commandspec.ArgJSON,
	}
	literals := map[string]string{"text": `"A"`, "a number": "5", "a boolean": "true"}
	// is is the one kind the runner sends of a type; "" is any.
	for typ, is := range map[string]string{
		"ID": "text", "String": "text", "T": "text", "D": "text", "E": "text",
		"Int": "a number", "Float": "a number", "N": "a number", "F": "a number", "Boolean": "a boolean", "B": "a boolean", "J": "", "X": "",
	} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			for _, flatten := range []int{0, 2} {
				for _, at := range []string{".v", ".items[0]", ".in.v", ".in.deep.v", ".in.list[0].v"} {
					for kind, lit := range literals {
						for _, form := range []string{"%s == %s", "%s != %s", "%s < %s", "%[2]s == %[1]s", "(%s | . == %s)", "(%s | IN(%s))", "([%s | select(. == %s)] | length > 0)", "(%s as $x | $x == %s)"} {
							when := fmt.Sprintf(form, at, lit)
							_, err := genWith(t, fmt.Sprintf(sdl, typ), Config{Scalars: scalars, InputObjects: InputObjects{Flatten: &flatten}}, Hook(named), Hook(func(m *Model) error {
								m.Field("drop").Confirm = &commandspec.Confirm{When: when}
								return nil
							}))
							want := is != "" && is != kind
							if want != (err != nil) || want && (!strings.Contains(err.Error(), "command drop: Confirm.When ") || !strings.Contains(err.Error(), " is "+is+" (")) {
								t.Errorf("%s, Flatten %d: %s: %v, want refused %v", typ, flatten, when, err, want)
							}
						}
					}
				}
			}
		})
	}
}

// A hook that changes how an argument is read changes what a comparison
// with it can be; where two ways to give a field differ, nothing is said.
func TestConfirmWhenFollowsAHooksKind(t *testing.T) {
	t.Parallel()
	const sdl = `scalar T input In { id: ID t: T zero: T = 0 } type Query { ping: Boolean } type Mutation { drop(id: ID!, t: T, zero: T = 0, s: String, flag: Boolean, in: In): Boolean! }`
	drop := func(set func(c *commandspec.Command), when string) func(m *Model) error {
		return edit("drop", func(c *commandspec.Command) {
			set(c)
			c.Confirm = &commandspec.Confirm{When: when}
		})
	}
	kind := func(arg, k string) func(c *commandspec.Command) {
		return func(c *commandspec.Command) { c.Arg(arg).Kind = k }
	}
	var cases []fitCase
	for when, tc := range map[string]struct {
		set  func(c *commandspec.Command)
		want string
	}{
		`.id == 5`:                {kind("id", commandspec.ArgInt), ""},
		`.id == "5"`:              {kind("id", commandspec.ArgInt), ".id is a number (ID!)"},
		`.t == 5 or .t == "x"`:    {kind("t", commandspec.ArgJSON), ""},
		`.t == 6`:                 {kind("t", commandspec.ArgInt), ""},
		`.in.id == 5`:             {kind("in.id", commandspec.ArgInt), ""},
		`.in.id == "5"`:           {kind("in.id", commandspec.ArgInt), ""}, // its JSON gives text
		`.s == "A"`:               {func(c *commandspec.Command) { c.Arg("s").Bool = &commandspec.BoolMap{True: "A", False: "B"} }, ""},
		`.flag == false`:          {func(c *commandspec.Command) { c.Arg("flag").Invert = &commandspec.Invert{} }, ""},
		`.id == "1" or .id == 1`:  {func(*commandspec.Command) {}, ""}, // both spellings: the one works
		`.id == 1 or .id == 2`:    {func(*commandspec.Command) {}, ".id is text (ID!), compared with 1"},
		`.zero == 0`:              {func(*commandspec.Command) {}, ""}, // the default
		`.in.zero == 0`:           {func(*commandspec.Command) {}, ""},
		`.in.t == 0`:              {func(*commandspec.Command) {}, ".in.t is text (T), compared with 0"},
		`(.id | tonumber) > 5`:    {func(*commandspec.Command) {}, ""},
		`.id > 5`:                 {func(*commandspec.Command) {}, ".id is text (ID!), compared with 5"},
		`.id == null or .t==null`: {func(*commandspec.Command) {}, ""},
	} {
		cases = append(cases, fitCase{name: when, set: drop(tc.set, when), want: tc.want})
	}
	slices.SortFunc(cases, func(a, b fitCase) int { return strings.Compare(a.name, b.name) })
	for _, tc := range cases {
		_, err := genWith(t, sdl, Config{Scalars: map[string]string{"T": commandspec.ArgTime}}, Hook(named), Hook(tc.set))
		if (tc.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}
