package agent_test

import (
	"fmt"
	"maps"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve answers from widgets, 120 of them, each with a key.
func Resolve(c *harness.Call) any {
	var ws []harness.Obj
	for i := 1; i <= 120; i++ {
		ws = append(ws, harness.Obj{"id": fmt.Sprintf("w%d", i), "name": fmt.Sprintf("Widget %d", i), "kind": []string{"BOLT", "NUT", "GEAR"}[i%3],
			"price": float64(i) + 0.5, "apiKey": fmt.Sprintf("wkey-sentinel-w%d", i), "chain": nil})
	}
	ws[1]["chain"] = ws[0]
	switch c.Field {
	case "widgets":
		p := fake.RelayPage(ws, fake.Int(c.Args, "first", 10), fake.Str(c.Args, "after"))
		p["totalCount"] = len(ws)
		return p
	case "widget":
		for _, w := range ws {
			if w["id"] == fake.Str(c.Args, "id") {
				return w
			}
		}
		return nil
	case "widgetsByColor":
		return fake.Anys(ws[:2])
	case "check":
		return fake.Int(c.Args, "big", 0)
	case "createWidget":
		w := maps.Clone(ws[0])
		w["id"], w["name"], w["kind"] = "w999", fake.Str(c.Args, "name"), fake.Str(c.Args, "kind")
		return w
	case "deleteWidget":
		return true
	case "rotateKey":
		w := maps.Clone(ws[0])
		w["id"] = fake.Str(c.Args, "id")
		return w
	}
	return nil
}
