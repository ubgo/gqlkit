package ties_test

import (
	"errors"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// tiesProbes are fills generation refuses.
func tiesProbes() []h.Probe {
	return []h.Probe{
		hooks.Probe("J14, J63: a secret that is filled", "Secret", func(m *commandgen.Model) error { return m.Fill(m.Field("signIn"), "pin", "Pin") }),
		hooks.Probe("J27: a path as the default of a file argument", "body", func(m *commandgen.Model) error {
			body := m.Field("upload").Arg("body")
			body.Fill, body.File, body.Default = nil, true, "./notes.txt"
			return nil
		}),
		hooks.Probe("J31, J62: one function for a Boolean and a number", "Fact", func(m *commandgen.Model) error {
			return errors.Join(m.Fill(m.Field("setYes"), "y", "Fact"), m.Fill(m.Field("setNum"), "n", "Fact"))
		}),
	}
}
