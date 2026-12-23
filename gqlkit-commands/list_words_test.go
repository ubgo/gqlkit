package commands

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const listWordsSDL = `
scalar JSON scalar Time
enum Color { RED BLUE }
input In { a: Int }
type Query { ok: Int
  ints(v: [Int!]!, n: String): Int ids(v: [ID!], n: String): Int texts(v: [String], n: String): Int floats(v: [Float], n: String): Int bools(v: [Boolean], n: String): Int
  enums(v: [Color!], n: String): Int times(v: [Time!], n: String): Int docs(v: [JSON], n: String): Int grid(v: [[Int]], n: String): Int objs(v: [In!], n: String): Int
}
`

// TestAListWordIsAListItem (blind test 7, I42): a list argument taken by
// position without "..." took one word and sent it as no list, and a JSON
// word meant the whole list where its flag means one item. Every kind of
// list × named with and without "...", set by hand, before another word, in a
// list made by hand (no Variadic) × one and three words sends what the flag
// sends.
func TestAListWordIsAListItem(t *testing.T) {
	t.Parallel()
	matrix(t)
	kinds := map[string][]string{
		"ints": {"1", "2", "3"}, "ids": {"a", "2", "c"}, "texts": {"x", "", "z"}, "floats": {"1.5", "2", "3"}, "bools": {"true", "false", "true"}, "enums": {"red", "BLUE", "RED"},
		"times": {"2030-01-02", "2031-01-02", "2032-01-02"}, "docs": {"[1,2]", `{"a":[]}`, "3"}, "grid": {"[1,2]", "[]", "[3]"}, "objs": {`{"a":1}`, `{"a":2}`, `{"a":3}`},
	}
	type way struct {
		set   func(m *commandgen.Model, c *commandspec.Command) error
		edit  func(c *commandspec.Command)
		most  int      // words taken; 0 all
		after []string // words behind
	}
	ways := map[string]way{
		"with dots":     {set: func(m *commandgen.Model, c *commandspec.Command) error { return m.Positional(c, "v...") }},
		"without dots":  {set: func(m *commandgen.Model, c *commandspec.Command) error { return m.Positional(c, "v") }},
		"by hand":       {set: func(_ *commandgen.Model, c *commandspec.Command) error { c.Arg("v").Positional = 1; return nil }},
		"a second word": {set: func(m *commandgen.Model, c *commandspec.Command) error { return m.Positional(c, "v", "n") }, most: 1, after: []string{"last"}},
		"after a word":  {set: func(m *commandgen.Model, c *commandspec.Command) error { return m.Positional(c, "n", "v") }},
		"a list made by hand": {set: func(m *commandgen.Model, c *commandspec.Command) error { return m.Positional(c, "v") },
			edit: func(c *commandspec.Command) { c.Arg("v").Variadic = false }, most: 1},
	}
	for name, w := range ways {
		list := genListWith(t, listWordsSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Time": commandspec.ArgTime}}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			for f := range kinds {
				if err := w.set(m, m.Field(f)); err != nil {
					return err
				}
			}
			return nil
		}))
		e := newEnv(t, list)
		e.edit = func(l *commandspec.List) {
			if w.edit != nil {
				for f := range kinds {
					w.edit(l.Command(f))
				}
			}
		}
		for f, words := range kinds {
			vars := func(args ...string) (any, int) {
				r := e.run("", append(append([]string{f}, args...), "--dry-run")...)
				var req struct{ Variables map[string]any }
				if r.code == 0 {
					if err := json.Unmarshal([]byte(r.stdout), &req); err != nil {
						t.Fatal(err)
					}
				}
				return req.Variables, r.code
			}
			for _, n := range []int{1, 3} {
				given := words[:n]
				var byFlag []string
				for _, x := range given {
					byFlag = append(byFlag, "--v", x)
				}
				byWord := slices.Concat(given, w.after)
				switch {
				case name == "after a word":
					byFlag, byWord = append(byFlag, "--n", "first"), append([]string{"first"}, given...)
				case w.after != nil:
					byFlag = append(byFlag, "--n", w.after[0])
				}
				want, code := vars(byFlag...)
				if code != 0 {
					t.Fatalf("%s %s: the flag: exit %d", name, f, code)
				}
				got, code := vars(byWord...)
				if w.most != 0 && n > w.most {
					if code != commandspec.ExitUsage {
						t.Errorf("%s, %s %q: exit %d, want 2", name, f, byWord, code)
					}
					continue
				}
				if code != 0 || !reflect.DeepEqual(got, want) {
					t.Errorf("%s, %s %q: exit %d, sends %v; its flag sends %v", name, f, byWord, code, got, want)
				}
			}
		}
		if help := e.run("", "ints", "--help").stdout; strings.Contains(help, "V...") != (w.most == 0) {
			t.Errorf("%s: help says\n%s", name, help)
		}
	}
}
