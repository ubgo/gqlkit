package pager_test

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve answers a page of the rows. The mode holds words: "n=9"
// the number of rows, "null=1" the row that is null (or, with "noedge",
// whose edge is), "norows=2" the page whose list is null, and "none" no page
// at all.
func Resolve(c *harness.Call) any {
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
	size := fake.Int(args, "first", fake.Int(args, "limit", fake.Int(args, "size", 4)))
	from := fake.Int(args, "offset", 0)
	switch no, ok := pageNo(c.Field, args); {
	case ok:
		from = no * size
	default:
		_, _ = fmt.Sscan(fake.Str(args, "after")+fake.Str(args, "startAfter"), &from)
	}
	rows := fake.Rows(from, size, total, func(i int) any {
		if i == none {
			return nil
		}
		return harness.Obj{"id": fmt.Sprint(i), "n": i, "live": i%3 != 2, "parent": fmt.Sprint(i + 2)}
	})
	if c.Field == "picked" {
		rows = fake.Rows(0, total, total, func(i int) any { return harness.Obj{"id": fmt.Sprint(i), "n": i, "live": i%3 != 2} })
	}
	if norows > 0 && from == (norows-1)*size {
		rows = nil
	}
	return page(c.Field, rows, from+size, size, total, noedge)
}

// pageNo is the page asked for, counted from 0.
func pageNo(field string, args map[string]any) (int, bool) {
	switch field {
	case "zero":
		return fake.Int(args, "no", 0), true
	case "liveNum", "numSize", "startNum":
		return fake.Int(args, "no", fake.Int(args, "page", 1)) - 1, true
	}
	return 0, false
}

func page(field string, rows []any, end, size, total int, noedge bool) any {
	more, next := end < total, any(nil)
	if more {
		next = fmt.Sprint(end)
	}
	info := harness.Obj{"hasNextPage": more, "endCursor": next}
	switch field {
	case "picked", "posts", "offIn", "offReq", "start", "valued":
		return rows
	case "relay", "conn":
		return harness.Obj{"nodes": rows, "pageInfo": info}
	case "edge", "edgeConn", "edgeOff":
		edges := make([]any, len(rows))
		for i, row := range rows {
			if row != nil || !noedge {
				edges[i] = harness.Obj{"cursor": "c", "node": row}
			}
		}
		return harness.Obj{"edges": edges, "pageInfo": info, "total": total}
	case "orders":
		return harness.Obj{"warnings": []any{harness.Obj{"code": "slow"}}, "orders": rows, "total": total}
	}
	return harness.Obj{"rows": rows, "next": next, "more": more, "pages": (total + size - 1) / size, "total": total}
}
