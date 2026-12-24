// Package fake holds what the scenarios' made-up servers share: reading
// arguments, cutting pages, and a server for any schema.
package fake

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Int reads an Int argument, def when it is not there.
func Int(args map[string]any, name string, def int) int {
	switch v := args[name].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return def
}

// Str reads a text or an ID, "" when it is not there.
func Str(args map[string]any, name string) string {
	if v, ok := args[name]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// Window is items[offset:offset+limit], cut to what there is; a limit below
// 0 is none.
func Window[T any](items []T, offset, limit int) []T {
	offset = min(offset, len(items))
	end := len(items)
	if limit >= 0 && offset+limit < end {
		end = offset + limit
	}
	return items[offset:end]
}

// Anys turns a typed list into the one the server answers from.
func Anys[T any](items []T) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}

// Many are n rows, counted from 1.
func Many(n int, row func(i int) any) []any { return Rows(0, n, n, row) }

// Rows are a page of rows counted from 1: size of them after the first from,
// out of total.
func Rows(from, size, total int, row func(i int) any) []any {
	rows := []any{}
	for i := from + 1; i <= total && len(rows) < size; i++ {
		rows = append(rows, row(i))
	}
	return rows
}

// RelayPage is a Relay connection of nodes; the cursor of the nth is "c<n>".
func RelayPage(nodes []harness.Obj, first int, after string) harness.Obj {
	start := 0
	if after != "" {
		start, _ = strconv.Atoi(after[1:])
	}
	edges := []any{}
	for i, n := range Window(nodes, start, first) {
		edges = append(edges, harness.Obj{"node": n, "cursor": "c" + strconv.Itoa(start+i+1)})
	}
	end := start + len(edges)
	var last any
	if len(edges) > 0 {
		last = "c" + strconv.Itoa(end)
	}
	return harness.Obj{"edges": edges, "pageInfo": harness.Obj{"hasNextPage": end < len(nodes), "endCursor": last}}
}
