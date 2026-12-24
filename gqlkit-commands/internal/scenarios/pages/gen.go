// Package pages is blind test 9's app of pages beside filters with the same
// names, secret lists, and the rows and columns of a table.
package pages

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{
		Config: hooks.Config(1, map[string]string{"JSON": commandspec.ArgJSON, "DateTime": commandspec.ArgTime}), Opts: []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "pages", Summary: "Pages and tables"}
	m.Secrets.Fields = []string{"Key.id", "Crate.codes"}
	m.Secrets.Public = []string{"*.id"}
	errs := hooks.Renames(m, map[string]string{"events": "event list", "users": "user list", "orders": "order list", "crates": "crate list", "feed": "feed", "notes": "note list", "items": "item list", "media": "medium list", "widgets": "widget list", "widget": "widget get", "createWidget": "widget create", "createCrate": "crate create"})
	// feed is not paged: a page would replace the default of its page object.
	for field, spec := range map[string]commandspec.PagingSpec{
		"events": {Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"},
		"users":  {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"},
		"orders": {Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "items"},
		"crates": {Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: "totalPages", Items: "rows"},
	} {
		spec.Max = 3 // lets a few rows be several pages
		errs = append(errs, m.Page(m.Field(field), spec))
	}
	m.Field("media").Output = &commandspec.CommandOutput{From: ".media"}
	hooks.Add(m, "every-user", "Print every user", commandspec.CustomSpec{}).Output = &commandspec.CommandOutput{}
	return errors.Join(append(errs, hooks.Define(m, "env", hooks.Pairs("", "s", "n"), "createWidget"))...)
}
