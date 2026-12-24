package wholes_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func wholesProbes() []h.Probe {
	return []h.Probe{
		hooks.Probe("K32: a fill over an object's default", "use FillWhenGiven", func(m *commandgen.Model) error { return m.Fill(m.Field("moveSet"), "d.x", "X") }),
		hooks.ArgProbe("K33: a hook's default over the schema's object", "moveSet", "d.x", "replaces the default", func(a *commandspec.Arg) { a.Default = "X" }),
	}
}
