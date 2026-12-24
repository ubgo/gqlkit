package bits_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// bitsProbes are settings generation refuses: each passed, and no run
// with it could work, or it did not do what it says.
func bitsProbes() []h.Probe {
	arg := hooks.ArgProbe
	return []h.Probe{
		arg("J4: a secret that is a file", "sheep", "output", "Secret", func(a *commandspec.Arg) { a.Secret, a.File = true, true }),
		arg("J7: a default that is no age", "echo", "at", "at", func(a *commandspec.Arg) { a.Default = "0" }),
		arg("J34: a switch on a list", "echo", "tags", "tags", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "rep", True: "a", False: "b"} }),
		arg("J34: a switch that sends no choice", "echo", "mode", "both Bool and Choices", func(a *commandspec.Arg) {
			a.Bool = &commandspec.BoolMap{Flag: "rep", True: "Merge", False: "wipe"}
		}),
		{Note: "J8: a failure mapped to 0", Fails: "0", Opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.Errors.Exact = map[string]int{"a": 0}; return nil })}},
		hooks.Alone("J66: a placeholder that may be two things", "both a word of Confirm.With and the argument id", func(m *commandgen.Model) error {
			m.Field("deleteUser").Confirm = &commandspec.Confirm{Message: "Delete {id}?", With: map[string]string{"id": "Note"}}
			return nil
		}),
	}
}
