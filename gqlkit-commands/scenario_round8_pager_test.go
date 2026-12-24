package commands

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round8Live is the jq of the paging page's own example: the live rows.
const round8Live = "[.rows[] | select(.live)]"

// round8PagerScenarios are pager: one list of six rows, of which 2 and 5
// are not live, read in every style. It joins tester A's paging schemas
// with B's pag.
func round8PagerScenarios() []*scenario {
	return []*scenario{{
		name: "round8-pager", app: "pager",
		opts:    []commandgen.Option{commandgen.Hook(round8PagerStyles), commandgen.Hook(round8PagerShapes)},
		resolve: round8PagerResolve,
		probes:  round8PagerProbes(),
		steps:   slices.Concat(round8PagerEnds(), round8PagerStarts(), round8PagerSelects(), round8PagerRuns()),
	}}
}

func round8PagerStyles(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "pager", Summary: "One list, every way to page it"}
	m.Paging.PageSize, m.Paging.MaxItems = 2, 12
	const style, rows = commandspec.PagingCursor, ".rows"
	var errs []error
	for field, spec := range map[string]commandspec.PagingSpec{
		"live":     {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: round8Live},
		"liveNum":  {Style: commandspec.PagingPage, Page: "page", Limit: "size", Items: round8Live},
		"liveCur":  {Style: style, Limit: "limit", Cursor: "after", Next: ".next", Items: round8Live},
		"posts":    {Style: style, Limit: "first", Cursor: "startAfter", Next: ".[-1].id", Items: "."},
		"relay":    {Style: commandspec.PagingRelay},
		"edge":     {Style: commandspec.PagingRelay},
		"zero":     {Style: commandspec.PagingPage, Page: "no", Limit: "size", HasNext: ".more", Items: rows, Start: commandspec.Ptr(0)},
		"offIn":    {Style: commandspec.PagingOffset, Limit: "page.limit", Offset: "page.offset", Items: "."},
		"offReq":   {Style: commandspec.PagingOffset, Limit: "page.limit", Offset: "page.offset", Items: "."},
		"offSize":  {Style: commandspec.PagingOffset, Limit: "pg.limit", Offset: "pg.offset", Items: rows},
		"curIn":    {Style: style, Limit: "page.limit", Cursor: "page.after", Next: ".next", Items: rows},
		"curSize":  {Style: style, Limit: "pg.limit", Cursor: "pg.after", Next: ".next", Items: rows},
		"numSize":  {Style: commandspec.PagingPage, Page: "pg.page", Limit: "pg.size", TotalPages: ".pages", Items: rows},
		"start":    {Style: commandspec.PagingOffset},
		"startNum": {Style: commandspec.PagingPage, Page: "no", Limit: "size", TotalPages: ".pages", Items: rows},
		"startCur": {Style: style},
		"valued":   {Style: commandspec.PagingOffset},
		"orders":   {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".orders"},
	} {
		errs = append(errs, m.Page(m.Field(field), spec))
	}
	return errors.Join(errs...)
}

func round8PagerShapes(m *commandgen.Model) error {
	m.Field("startNum").Arg("no").Default = float64(2)
	m.Values["from"] = &commandspec.Value{Default: commandspec.Ptr("2")}
	m.Values["many"] = &commandspec.Value{Default: commandspec.Ptr("3")}
	m.Field("picked").Output.From = "map(select(.live))"
	m.Field("edgeOff").Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "n")}
	m.Output.Formats = map[string]*commandspec.Format{"ids": {Kind: commandspec.FormatLines, Path: ".id"}}
	return errors.Join(
		m.Fill(m.Field("valued"), "offset", "from"), m.Fill(m.Field("valued"), "limit", "many"),
		m.Select(m.Field("conn"), "id"), m.Select(m.Field("edgeConn"), "id"),
	)
}

// round8PagerResolve answers a page of the rows. The mode holds words: "n=9"
// the number of rows, "null=1" the row that is null (or, with "noedge",
// whose edge is), "norows=2" the page whose list is null, and "none" no page
// at all.
func round8PagerResolve(c *scenCall) any {
	total, none, norows, noedge := 6, 0, 0, false
	for _, word := range strings.Fields(c.Mode) {
		switch word {
		case "none":
			return nil
		case "noedge":
			noedge = true
		default:
			_, _ = fmt.Sscanf(word, "n=%d", &total)
			_, _ = fmt.Sscanf(word, "null=%d", &none)
			_, _ = fmt.Sscanf(word, "norows=%d", &norows)
		}
	}
	args := map[string]any{}
	for _, from := range []any{c.Args, c.Args["page"], c.Args["pg"]} {
		m, _ := from.(map[string]any)
		for k, v := range m {
			args[k] = v
		}
	}
	size := argInt(args, "first", argInt(args, "limit", argInt(args, "size", 4)))
	from := argInt(args, "offset", 0)
	switch no, ok := round8PageNo(c.Field, args); {
	case ok:
		from = no * size
	default:
		_, _ = fmt.Sscan(argStr(args, "after")+argStr(args, "startAfter"), &from)
	}
	rows := round8Rows(from, size, total, func(i int) any {
		if i == none {
			return nil
		}
		return obj{"id": fmt.Sprint(i), "n": i, "live": i%3 != 2, "parent": fmt.Sprint(i + 2)}
	})
	if c.Field == "picked" {
		rows = round8Rows(0, total, total, func(i int) any { return obj{"id": fmt.Sprint(i), "n": i, "live": i%3 != 2} })
	}
	if norows > 0 && from == (norows-1)*size {
		rows = nil
	}
	return round8PagerPage(c.Field, rows, from+size, size, total, noedge)
}

// round8PageNo is the page asked for, counted from 0.
func round8PageNo(field string, args map[string]any) (int, bool) {
	switch field {
	case "zero":
		return argInt(args, "no", 0), true
	case "liveNum", "numSize", "startNum":
		return argInt(args, "no", argInt(args, "page", 1)) - 1, true
	}
	return 0, false
}

func round8PagerPage(field string, rows []any, end, size, total int, noedge bool) any {
	more, next := end < total, any(nil)
	if more {
		next = fmt.Sprint(end)
	}
	info := obj{"hasNextPage": more, "endCursor": next}
	switch field {
	case "picked", "posts", "offIn", "offReq", "start", "valued":
		return rows
	case "relay", "conn":
		return obj{"nodes": rows, "pageInfo": info}
	case "edge", "edgeConn", "edgeOff":
		edges := make([]any, len(rows))
		for i, row := range rows {
			if row != nil || !noedge {
				edges[i] = obj{"cursor": "c", "node": row}
			}
		}
		return obj{"edges": edges, "pageInfo": info, "total": total}
	case "orders":
		return obj{"warnings": []any{obj{"code": "slow"}}, "orders": rows, "total": total}
	}
	return obj{"rows": rows, "next": next, "more": more, "pages": (total + size - 1) / size, "total": total}
}
