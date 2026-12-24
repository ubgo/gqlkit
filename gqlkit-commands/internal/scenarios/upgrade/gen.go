// Package upgrade is blind test 4's app that moves from one schema to the
// next: an argument and a field renamed, another paging style, a command gone.
package upgrade

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the app before and after its API changed.
func Lists() []harness.List {
	list := func(dir, schema string, v int) harness.List {
		return harness.List{
			Dir:    dir,
			Config: commandgen.Config{Schema: []string{schema}, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
			Opts:   []commandgen.Option{commandgen.Hook(hook(v))},
		}
	}
	return []harness.List{list("cmdlist_v1", "v1.graphql", 1), list("cmdlist_v2", "v2.graphql", 2)}
}

// hook is the upgrade app's hook for schema v1 or v2.
func hook(v int) func(m *commandgen.Model) error {
	return func(m *commandgen.Model) error {
		m.App = commandspec.App{Name: "gizmo", Summary: "Widgets, before and after an upgrade"}
		if v == 1 {
			return errors.Join(
				m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
				m.Edit("widgets", func(c *commandspec.Command) error {
					return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
				}),
			)
		}
		return errors.Join(
			m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "widgetId") }),
			m.Edit("widgets", func(c *commandspec.Command) error {
				return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"})
			}),
		)
	}
}
