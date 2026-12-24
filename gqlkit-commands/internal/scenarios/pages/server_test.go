package pages_test

import (
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Stream is what the secret fields hold.
const (
	Stream = "cedar-lantern"
)

// Resolve is a server of seven users, that gives at most five a
// time and three unless asked.
func Resolve() func(c *harness.Call) any {
	made := fake.Answer(nil)
	users := fake.Many(7, func(i int) any {
		n := strconv.Itoa(i)
		return harness.Obj{"id": "u" + n, "name": "User " + n, "key": harness.Obj{"id": Stream}}
	})
	page := func(args map[string]any, size string, start int) ([]any, string, bool) {
		n := fake.Int(args, size, 3)
		rows := fake.Window(users, start, min(n, 5))
		end := start + len(rows)
		return rows, strconv.Itoa(end), end < len(users)
	}
	from := func(args map[string]any) int {
		n, _ := strconv.Atoi(fake.Str(args, "after"))
		return n
	}
	connection := func(args map[string]any) any {
		rows, end, more := page(args, "first", from(args))
		var edges []any
		for _, r := range rows {
			edges = append(edges, harness.Obj{"node": r})
		}
		return harness.Obj{"edges": edges, "pageInfo": harness.Obj{"hasNextPage": more, "endCursor": end}}
	}
	return func(c *harness.Call) any {
		switch c.Field {
		case "events":
			return connection(c.Args)
		case "feed":
			in, _ := c.Args["page"].(map[string]any)
			return connection(in)
		case "users":
			rows, _, _ := page(c.Args, "limit", fake.Int(c.Args, "offset", 0))
			return rows
		case "orders":
			rows, end, more := page(c.Args, "limit", from(c.Args))
			if !more {
				return harness.Obj{"items": rows, "nextCursor": nil}
			}
			return harness.Obj{"items": rows, "nextCursor": end}
		case "crates":
			size := min(fake.Int(c.Args, "pageSize", 3), 5)
			rows, _, _ := page(c.Args, "pageSize", (fake.Int(c.Args, "pageNo", 1)-1)*size)
			return harness.Obj{"rows": rows, "totalPages": (len(users) + size - 1) / size}
		case "createCrate":
			return harness.Obj{"id": "c1", "codes": []any{Stream, Stream}}
		}
		return made(c)
	}
}
