package fills_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

func fillsProbes() []h.Probe {
	return []h.Probe{
		hooks.Probe("K18: Required taken off what the API requires", "name", func(m *commandgen.Model) error { m.Field("signIn").Arg("name").Required = false; return nil }),
		hooks.Probe("K4: a word that is filled", "Positional", func(m *commandgen.Model) error { return m.Fill(m.Field("zoneWord"), "zone", "Zone") }),
		hooks.Probe("K3: a default beside a fill", "Default", func(m *commandgen.Model) error { m.Field("atStation").Arg("stationId").Default = "hd"; return nil }),
		hooks.Probe("ok: a fill of an argument the command has not", "nope", func(m *commandgen.Model) error { return m.Fill(m.Field("signIn"), "nope", "OrgID") }),
		hooks.Probe("ok: one function for two types", "OrgID", func(m *commandgen.Model) error { return m.Fill(m.Field("signIn"), "name", "OrgID") }),
	}
}
