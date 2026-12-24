package tells_test

import (
	"errors"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func tellsProbes() []h.Probe {
	return []h.Probe{
		hooks.ArgProbe("K29: a short form the runner has", "widget", "id", "-o", func(a *commandspec.Arg) { a.Short = "o" }),
		hooks.Probe("K21: one function for two kinds", "When", func(m *commandgen.Model) error {
			return errors.Join(m.Fill(m.Field("between"), "from", "When"), m.Fill(m.Field("between"), "to", "When"))
		}),
	}
}
