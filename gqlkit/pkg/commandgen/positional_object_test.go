package commandgen

import (
	"fmt"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// An input object is found by its name in Positional, Fill and FillAll with
// Flatten 0, where the whole object is its one argument: a hook's
// m.Positional(c, "in") failed with "no argument in" once that argument was
// a whole-object one (blind test 5, F66). At the other levels the object is
// several arguments and is refused, as before.
func TestHelpersFindAWholeObject(t *testing.T) {
	t.Parallel()
	helpers := map[string]func(*Model, *commandspec.Command) error{
		"Positional": func(m *Model, c *commandspec.Command) error { return m.Positional(c, "in") },
		"Fill":       func(m *Model, c *commandspec.Command) error { return m.Fill(c, "in", "body") },
		"FillAll":    func(m *Model, _ *commandspec.Command) error { return m.FillAll("in", "body") },
	}
	for _, levels := range []int{0, 1, 2, 9} {
		for name, help := range helpers {
			for _, op := range []string{"flat", "deep", "only", "loop", "maybe"} {
				id := fmt.Sprintf("flatten %d %s %s", levels, name, op)
				fields := false
				res, err := genWith(t, wholeSDL, Config{InputObjects: InputObjects{Flatten: &levels}}, Hook(func(m *Model) error {
					for _, a := range m.Field(op).Args {
						fields = fields || a.Field != ""
					}
					return help(m, m.Field(op))
				}))
				if fields {
					if (err == nil) != (name == "FillAll") || levels == 0 {
						t.Errorf("%s: an object of several arguments: %v", id, err)
					}
					continue
				}
				if err != nil {
					t.Errorf("%s: %v", id, err)
					continue
				}
				w := res.Model.Field(op).Whole("in")
				if w == nil || name == "Positional" && w.Positional != 1 || name != "Positional" && w.Source == nil {
					t.Errorf("%s: %+v", id, w)
				}
			}
		}
	}
}
