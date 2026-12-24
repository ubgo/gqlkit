package probe_test

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

const (
	// Total is how many items the probe server holds.
	Total = 23
)

// Resolve pages through 23 items. Its modes: cap5 never gives
// more than 5 a page, err2 fails from the second page on, http2 answers
// it with HTTP 503.
func Resolve(c *harness.Call) any {
	items := func(from, n int) []any {
		if c.Mode == "cap5" {
			n = min(n, 5)
		}
		out := []any{}
		for i := from; i < Total && i < from+n; i++ {
			out = append(out, harness.Obj{"id": fmt.Sprint("i", i+1), "name": fmt.Sprint("Item ", i+1)})
		}
		return out
	}
	after, _ := strconv.Atoi(strings.TrimPrefix(fake.Str(c.Args, "after"), "c"))
	page, _ := c.Args["page"].(map[string]any)
	offset := fake.Int(c.Args, "offset", fake.Int(page, "offset", 0))
	start := 1
	if c.Field == "numMore" {
		start = 0
	}
	number := fake.Int(c.Args, "page", start)
	if later := after > 0 || offset > 0 || c.Field != "offIn" && number > start; later {
		switch c.Mode {
		case "err2":
			return harness.Err("boom", "BROKEN")
		case "http2":
			return harness.Raw{Status: 503}
		}
	}
	switch c.Field {
	case "relay", "relayEdges":
		n := fake.Int(c.Args, "first", 5)
		its := items(after, n)
		conn := harness.Obj{"pageInfo": harness.Obj{"hasNextPage": after+len(its) < Total, "endCursor": fmt.Sprint("c", after+len(its))}, "totalCount": Total}
		var edges []any
		for _, it := range its {
			edges = append(edges, harness.Obj{"node": it})
		}
		conn["nodes"], conn["edges"] = its, edges
		return conn
	case "cur":
		n := fake.Int(c.Args, "limit", 5)
		var next any
		if after+n < Total {
			next = fmt.Sprint("c", after+n)
		}
		return harness.Obj{"items": items(after, n), "nextCursor": next, "total": Total}
	case "off":
		return items(offset, fake.Int(c.Args, "limit", 5))
	case "offIn":
		return items(offset, fake.Int(page, "limit", 5))
	case "offObj":
		return harness.Obj{"rows": items(offset, fake.Int(c.Args, "limit", 5)), "total": Total}
	case "num", "numMore", "numShort", "numStr":
		size := fake.Int(c.Args, "perPage", 5)
		its := items((number-start)*size, size)
		pages := (Total + size - 1) / size
		if c.Field == "numStr" {
			names := []any{}
			for _, it := range its {
				names = append(names, it.(harness.Obj)["name"])
			}
			return harness.Obj{"rows": names, "totalPages": pages}
		}
		return harness.Obj{"rows": its, "totalPages": pages, "meta": harness.Obj{"hasMore": (number-start+1)*size < Total, "total": Total}}
	case "put", "putReq", "item":
		return harness.Obj{"id": "1", "name": "n"}
	case "items":
		return items(0, 3)
	}
	return true
}
