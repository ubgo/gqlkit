package pages_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pagesProbes are settings the generator refuses. A page written into feed's
// page object lost the order and the filter of its default.
func pagesProbes() []h.Probe {
	return []h.Probe{hooks.Probe("ok: a page over an object's default", "argument page.first is a field of page, which has a default in the schema", func(m *commandgen.Model) error {
		return m.Page(m.Field("feed"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "page.first", Cursor: "page.after", Items: "edges.node"})
	})}
}
