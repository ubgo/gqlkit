package upgrade_test

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve answers from the widgets of both schemas.
func Resolve(c *harness.Call) any {
	ws := []harness.Obj{{"id": "w1", "name": "One", "ownerId": "o1"}, {"id": "w2", "name": "Two", "ownerId": "o1"}, {"id": "w3", "name": "Three", "ownerId": "o2"}}
	switch c.Field {
	case "widget":
		id := fake.Str(c.Args, "id") + fake.Str(c.Args, "widgetId")
		for _, w := range ws {
			if w["id"] == id {
				return w
			}
		}
		return nil
	case "widgets":
		if _, ok := c.Args["first"]; ok || c.Args["after"] != nil {
			return fake.RelayPage(ws, fake.Int(c.Args, "first", 2), fake.Str(c.Args, "after"))
		}
		return fake.Anys(fake.Window(ws, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 10)))
	case "gadgetCount":
		return 7
	case "createWidget":
		return ws[0]
	}
	return nil
}
