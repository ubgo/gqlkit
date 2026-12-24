package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAnOpenMatchIsNoted (blind test 9, K69): the summary names a
// Confirm.Match whose argument a run may have no value for, on a replaced
// command too, and no other.
func TestAnOpenMatchIsNoted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		match string
		edit  func(c *commandspec.Command)
		noted bool
	}{
		"required":         {match: "id"},
		"optional":         {match: "name", noted: true},
		"optional, custom": {match: "name", edit: func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace} }, noted: true},
		"made required":    {match: "name", edit: func(c *commandspec.Command) { c.Arg("name").Required = true }},
		"default":          {match: "name", edit: func(c *commandspec.Command) { c.Arg("name").Default = "w" }},
	} {
		res, err := genWith(t, matchGenSDL, Config{}, Hook(func(m *Model) error {
			c := m.Field("dropWidget")
			c.Confirm = &commandspec.Confirm{Match: tc.match}
			if tc.edit != nil {
				tc.edit(c)
			}
			return nil
		}))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		says := slices.ContainsFunc(res.Summary.Notes, func(n string) bool { return strings.Contains(n, "no value for argument "+tc.match) })
		if says != tc.noted {
			t.Errorf("%s: noted %v, want %v: %q", name, says, tc.noted, res.Summary.Notes)
		}
	}
}
