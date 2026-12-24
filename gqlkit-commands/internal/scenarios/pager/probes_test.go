package pager_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pagerProbes are paging settings generation refuses, and the hints
// it gives instead.
func pagerProbes() []h.Probe {
	page := func(note, field, fails string, spec commandspec.PagingSpec) h.Probe {
		return h.Probe{Note: note, Fails: fails, Builds: fails == "", Alone: true, Opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { return m.Page(m.Field(field), spec) })}}
	}
	offset := func(items string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: items}
	}
	cursor := func(next, hasNext string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: next, HasNext: hasNext, Items: "rows"}
	}
	return []h.Probe{
		page("J16: a style alone where an answer has two lists", "orders", "warnings", commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		page("J16: the cursor style too", "ordersCur", "facets", commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		page("J15: items by their path", "edgeOff", "", offset("edges.node")),
		page("J15: items as jq", "edgeOff", "Paging.Items", offset("[.edges[].node]")),
		page("J22: items of two lists", "orders", "Items", offset("[.warnings[], .orders[]]")),
		page("J22: items of no list it names", "live", "Items", offset("[.. | objects]")),
		page("ok: a path nothing has", "liveCur", ".nxt", cursor(".nxt", "")),
		page("ok: an end that is no Boolean", "liveCur", "HasNext", cursor(".next", ".total")),
		page("ok: a style nobody knows", "live", "sideways", commandspec.PagingSpec{Style: "sideways"}),
		page("ok: an argument the command has not", "live", "skip", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "skip", Items: "rows"}),
	}
}
