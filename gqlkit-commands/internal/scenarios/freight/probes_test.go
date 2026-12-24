package freight_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func probes() []h.Probe {
	return []h.Probe{
		hooks.Probe("D14: an unknown placeholder fails generation", "idd", func(m *commandgen.Model) error {
			m.Field("purgeWarehouse").Confirm = &commandspec.Confirm{Message: "Purge {idd} {id}?"}
			return nil
		}),
		hooks.Probe("D20: a ListVerb no command uses", "ls", func(m *commandgen.Model) error { m.ListVerb = "ls"; return nil }),
		hooks.Probe("relay on an offset list", "names no Cursor argument", func(m *commandgen.Model) error {
			return m.Page(m.Field("warehouses"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
		}),
		hooks.Probe("a misspelt Secrets.Fields entry", "Shipment.trackingSecrets", func(m *commandgen.Model) error {
			m.Secrets.Fields = append(m.Secrets.Fields, "Shipment.trackingSecrets")
			return nil
		}),
	}
}
