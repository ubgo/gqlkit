package commands

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7 (I44): comparing two lists walked every path to a type, so
// 15 filters that hold each other gave no answer. The runner's walks over
// the types (describe, llms.txt, help, the check of an object's JSON, the
// defaults a confirmation reads) end for 60 of them, each held three times
// by the one before, with and without a default. The bound is a minute for
// what takes milliseconds: a walk over the paths has 3^60 of them.
func TestLinkedInputsStaySmallInEveryRun(t *testing.T) {
	t.Parallel()
	const n = 60
	for name, def := range map[string]string{"no default": "", "defaults": " = {}"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var sdl, deep strings.Builder
			for i := range n {
				next := fmt.Sprintf("W%d", min(i+1, n-1))
				if i == n-1 {
					fmt.Fprintf(&sdl, "input W%d { and: [W0!] name: String! = \"x\" }\n", i)
					continue
				}
				fmt.Fprintf(&sdl, "input W%d { and: [W%d!] a: %s%s b: %s%s c: %s%s name: String! = \"x\" }\n", i, i, next, def, next, def, next, def)
			}
			for range n - 1 {
				deep.WriteString(`{"a":`)
			}
			deep.WriteString(`{"nope":1}` + strings.Repeat("}", n-1))
			sdl.WriteString("type Query { ok: Int } type Mutation { drop(where: W0): Int }")
			e := newEnv(t, genListWith(t, sdl.String(), commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop?", When: `.where.a.name == "x"`}
				return nil
			})))
			e.fake.on("drop", "1")
			done := make(chan bool, 1)
			go func() {
				defer close(done)
				for _, r := range []struct {
					args []string
					exit int
				}{
					{[]string{"describe", "--json"}, 0}, {[]string{"describe", "--llms"}, 0}, {[]string{"drop", "--help"}, 0},
					{[]string{"drop", "--where-json", deep.String(), "--yes"}, commandspec.ExitUsage},
					{[]string{"drop", "--where-json", `{"a":{}}`}, commandspec.ExitConfirmationRequired},
					{[]string{"drop", "--where-json", `{}`, "--yes"}, 0},
				} {
					if got := e.run("", r.args...); got.code != r.exit {
						t.Errorf("%.60v: exit %d, want %d: %.300s", r.args, got.code, r.exit, got.stderr)
					}
				}
			}()
			select {
			case <-done:
			case <-time.After(time.Minute):
				t.Error("no answer in a minute")
			}
		})
	}
}
