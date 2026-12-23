package commandgen

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// linkedShapes are the ways n types can hold each other: how a schema
// generated from a database links its filters.
var linkedShapes = map[string]func(i, n int) []int{
	"chain":   func(i, n int) []int { return []int{min(i+1, n-1)} },
	"diamond": func(i, n int) []int { return []int{min(i+1, n-1), min(i+1, n-1), min(i+2, n-1)} },
	"ring":    func(i, n int) []int { return []int{(i + 1) % n, (i + n - 1) % n} },
	"all to all": func(_, n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	},
}

// linkedSDL has n filter inputs, each with and, or and not of itself, and n
// output types, linked as links says. extra is one more field of the last
// input and of the last type.
func linkedSDL(n int, links func(i, n int) []int, required bool, extra string) string {
	var b strings.Builder
	null := ""
	if required {
		null = "!"
	}
	for i := range n {
		fmt.Fprintf(&b, "input W%d { and: [W%d!] or: [W%d!] not: W%d name: String%s", i, i, i, i, null)
		out := ""
		for k, to := range links(i, n) {
			link := "[W%d!]"
			if required && to > i {
				link = "W%d!"
			}
			fmt.Fprintf(&b, " l%d: "+link, k, to)
			out += fmt.Sprintf(" l%d(where: W%d): [T%d!]", k, to, to)
		}
		if i == n-1 {
			b.WriteString(" " + extra)
			out += " " + extra
		}
		fmt.Fprintf(&b, " }\ntype T%d { id: ID! name: String%s }\n", i, out)
	}
	b.WriteString("type Query { find(where: W0): T0 all(where: [W0!]!): [T0!]! last(where: W" + fmt.Sprint(n-1) + "): T0 }\n")
	return b.String()
}

// linkedTime is far more than any of these takes when the walk is over the
// types (milliseconds), and far less than one over the paths, which triple
// for each type.
const linkedTime = time.Minute

// Blind test 7 (I44): the second Generate over filters that hold each other
// compared every path to each type and gave no answer from 15 types on.
// Every shape of links × sizes far past that × what changed: each run ends,
// a small one and one four times its size name the change alike, and a
// change of one field of one type is a few lines, not one for each path.
func TestLinkedTypesStaySmall(t *testing.T) {
	t.Parallel()
	for shape, links := range linkedShapes {
		for _, required := range []bool{false, true} {
			for change, edit := range map[string][2]string{
				"nothing": {"", ""}, "a field gone": {"x: Int", ""}, "a field added": {"", "x: Int"}, "another type": {"x: Int", "x: Boolean"}, "required now": {"x: Int", "x: Int!"},
			} {
				t.Run(fmt.Sprintf("%s required=%v %s", shape, required, change), func(t *testing.T) {
					t.Parallel()
					done := make(chan [2][]string, 1)
					go func() {
						var got [2][]string
						for i, n := range []int{10, 40} {
							out := filepath.Join(t.TempDir(), "cmdlist")
							generateInto(t, out, linkedSDL(n, links, required, edit[0]), Hook(named))
							for _, c := range generateInto(t, out, linkedSDL(n, links, required, edit[1]), Hook(named)).Changes {
								got[i] = append(got[i], c.Text)
							}
						}
						done <- got
					}()
					select {
					case got := <-done:
						if len(got[0]) != len(got[1]) || len(got[0]) > 6 || (len(got[0]) == 0) != (edit[0] == edit[1]) {
							t.Errorf("10 types give %d lines, 40 give %d:\n%s\n--\n%s", len(got[0]), len(got[1]), strings.Join(got[0], "\n"), strings.Join(got[1], "\n"))
						}
					case <-time.After(linkedTime):
						t.Errorf("no answer in %s", linkedTime)
					}
				})
			}
		}
	}
	t.Run("one more table", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "cmdlist")
		generateInto(t, out, linkedSDL(39, linkedShapes["chain"], false, ""), Hook(named))
		if got := generateInto(t, out, linkedSDL(40, linkedShapes["chain"], false, ""), Hook(named)).Changes; len(got) > 6 {
			t.Errorf("%d lines", len(got))
		}
	})
}
