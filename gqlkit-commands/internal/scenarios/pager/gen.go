// Package pager is blind test 8's one list with every way to page it.
package pager

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{Opts: []commandgen.Option{commandgen.Hook(styles), commandgen.Hook(shapes)}}}
}

func styles(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "pager", Summary: "One list, every way to page it"}
	m.Paging.PageSize, m.Paging.MaxItems = 2, 12
	const cursor, page, offset = commandspec.PagingCursor, commandspec.PagingPage, commandspec.PagingOffset
	var errs []error
	for field, spec := range map[string]commandspec.PagingSpec{
		"live":     {Style: offset, Limit: "limit", Offset: "offset", Items: "rows"},
		"liveNum":  {Style: page, Page: "page", Limit: "size", Items: "rows"},
		"liveCur":  {Style: cursor, Limit: "limit", Cursor: "after", Next: "next", Items: "rows"},
		"relay":    {Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes"},
		"edge":     {Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"},
		"zero":     {Style: page, Page: "no", Limit: "size", HasNext: "more", Items: "rows", Start: commandspec.Ptr(0)},
		"offIn":    {Style: offset, Limit: "page.limit", Offset: "page.offset"},
		"offReq":   {Style: offset, Limit: "page.limit", Offset: "page.offset"},
		"offSize":  {Style: offset, Limit: "pg.limit", Offset: "pg.offset", Items: "rows"},
		"curIn":    {Style: cursor, Limit: "page.limit", Cursor: "page.after", Next: "next", Items: "rows"},
		"curSize":  {Style: cursor, Limit: "pg.limit", Cursor: "pg.after", Next: "next", Items: "rows"},
		"numSize":  {Style: page, Page: "pg.page", Limit: "pg.size", TotalPages: "pages", Items: "rows"},
		"start":    {Style: offset, Limit: "limit", Offset: "offset"},
		"startNum": {Style: page, Page: "no", Limit: "size", TotalPages: "pages", Items: "rows"},
		"startCur": {Style: cursor, Limit: "limit", Cursor: "after", Next: "next", Items: "rows"},
		"orders":   {Style: offset, Limit: "limit", Offset: "offset", Items: "orders"},
	} {
		errs = append(errs, m.Page(m.Field(field), spec))
	}
	return errors.Join(errs...)
}

func shapes(m *commandgen.Model) error {
	m.Field("picked").Output = &commandspec.CommandOutput{From: "map(select(.live))"}
	m.Field("edgeOff").Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "n")}
	return errors.Join(
		hooks.Define(m, "ids", *hooks.IDs(), "live", "orders"),
		m.Select(m.Field("conn"), "nodes { id } pageInfo { hasNextPage endCursor }"), m.Select(m.Field("edgeConn"), "edges { node { id } } pageInfo { hasNextPage endCursor }"),
	)
}
