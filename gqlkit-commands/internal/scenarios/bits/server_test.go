package bits_test

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve is the made-up server, whose items are four.
func Resolve() func(c *harness.Call) any {
	made := fake.Answer(nil)
	return func(c *harness.Call) any {
		if c.Mode != "" || c.Field != "items" && c.Field != "ordered" {
			return made(c)
		}
		return []any{
			harness.Obj{"id": "1", "name": "north", "size": 3}, harness.Obj{"id": "2", "name": "south", "size": 4},
			harness.Obj{"id": "3", "name": "north", "size": 5}, harness.Obj{"id": "4", "name": "east", "size": 6},
		}
	}
}
