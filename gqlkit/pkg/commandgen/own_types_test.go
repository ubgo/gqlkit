package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestInputTypesThatHoldThemselves (blind test 8, J45): a type that holds
// itself has its fields again below the ones with flags, where only the
// object's JSON gives them: the secret hint, the required fields and the
// enum values that help names all say so, and the walk ends. Each way to
// hold itself × how deep the flags go; the hint applied as printed leaves
// none for the command.
func TestInputTypesThatHoldThemselves(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, types string
		deeper      func(levels int) string // the way to the first Step below the flags
	}{
		{"directly", `input Step { name: String! mode: Mode! password: String next: Step }`, func(levels int) string { return strings.Repeat("next.", levels) }},
		{"in a list", `input Step { name: String! mode: Mode! password: String next: [Step!] }`, func(levels int) string { return strings.Repeat("next[].", min(levels, 1)) }},
		{"through another", `input Step { name: String! mode: Mode! password: String via: Link } input Link { next: Step }`, func(levels int) string { return strings.Repeat("via.next.", (levels+1)/2) }},
		{"through a list of another", `input Step { name: String! mode: Mode! password: String via: [Link!] } input Link { next: Step }`, func(levels int) string { return strings.Repeat("via[].next.", min(levels, 1)) }},
		{"twice", `input Step { name: String! mode: Mode! password: String next: Step other: Step }`, func(levels int) string { return strings.Repeat("next.", levels) }},
	} {
		for levels := range 4 {
			at := fmt.Sprintf("%s, %d levels of flags", tc.name, levels)
			sdl := "enum Mode { FAST SLOW } type Query { ping: Int } type Mutation { run(step: Step!): Int } " + tc.types
			gen := func(edit func(c *commandspec.Command)) (*Result, *commandspec.Command, string) {
				res, err := genWith(t, sdl, Config{InputObjects: InputObjects{Flatten: &levels}}, Hook(func(m *Model) error {
					edit(m.Field("run"))
					return nil
				}))
				if err != nil {
					t.Fatalf("%s: %v", at, err)
				}
				var hints strings.Builder
				for _, h := range res.Summary.Hints {
					if h.Kind == HintSecret {
						hints.WriteString(h.Text + "\n")
					}
				}
				return res, res.Model.Field("run"), hints.String()
			}
			// Every hint about a field's own flag is applied first.
			res, c, hints := gen(func(c *commandspec.Command) {
				for _, a := range c.Args {
					if strings.HasSuffix(a.Name, ".password") {
						a.Secret = true
					}
				}
			})
			path := tc.deeper(levels)
			if want := "step." + strings.ReplaceAll(path, "[]", "") + "password"; !strings.Contains(hints, want) || !strings.Contains(hints, `c.Whole("step").Secret = true`) {
				t.Errorf("%s: the hints lack %s: %s", at, want, hints)
			}
			whole := c.Whole("step")
			if needs := strings.Join(whole.Needs, " "); !strings.Contains(" "+needs+" ", " "+path+"name ") {
				t.Errorf("%s: needs %q lack %sname", at, needs, path)
			}
			if notes := strings.Join(commandspec.JSONEnumNotes(res.Model.List, c)[whole], " "); !strings.Contains(notes, path+"mode") {
				t.Errorf("%s: the enum note %q lacks %smode", at, notes, path)
			}
			if _, _, left := gen(func(c *commandspec.Command) { c.Whole("step").Secret = true }); left != "" {
				t.Errorf("%s: the hint applied leaves %s", at, left)
			}
		}
	}
}
