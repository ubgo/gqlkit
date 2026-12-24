package harbor_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// What the harbor hides: a vessel's bridge code, a person's pin and a boarding
// pass's phrase.
const (
	Bridge = "willow-bark"
	Pin    = "thistle-down"
	Pass   = "amber-finch"
	Door   = "maple-river"
)

// people and the functions after it are the server's data.
func people(i int) harness.Obj {
	return harness.Obj{"__typename": "Person", "id": fmt.Sprint("m", i), "name": fmt.Sprint("Mate ", i), "email": fmt.Sprintf("mate%d@example.com", i), "pin": Pin}
}

func berth(i int) harness.Obj {
	return harness.Obj{"__typename": "Berth", "id": fmt.Sprint("b", i), "number": i, "free": i%2 == 0, "pricePerDay": json.Number(fmt.Sprintf("10.%d0", i)), "grid": []any{[]any{1, 2}}}
}

func vessel(id string, i int) harness.Obj {
	return harness.Obj{
		"__typename": "Vessel", "id": id, "label": fmt.Sprint("Möwe ", i), "bridgeCode": Bridge, "state": "MOORED", "lengthM": json.Number("12.50"), "tonnage": json.Number(fmt.Sprintf("900719925474099%d", i)),
		"builtOn": "2020-01-02", "updatedAt": "2026-12-20T10:00:00Z", "captain": people(i), "berth": berth(i), "tags": []any{"a", "b"}, "meta": harness.Obj{"k": i},
	}
}

func many(n int, item func(i int) harness.Obj) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = item(i + 1)
	}
	return out
}

// lists answers the paged fields: six vessels, five berths,
// people and manifests. Its mode loop repeats a cursor.
func lists(c *harness.Call) any {
	switch c.Field {
	case "vessels":
		all := many(6, func(i int) harness.Obj { return vessel(fmt.Sprint("v", i), i) })
		start, _ := strconv.Atoi(strings.TrimPrefix(fake.Str(c.Args, "after"), "c"))
		items := fake.Window(all, start, fake.Int(c.Args, "first", 3))
		end := fmt.Sprint("c", start+len(items))
		if c.Mode == "loop" && start+len(items) == len(all) {
			end = "c2"
		}
		edges := []any{}
		for _, it := range items {
			edges = append(edges, harness.Obj{"cursor": it.(harness.Obj)["id"], "node": it})
		}
		return harness.Obj{"edges": edges, "totalCount": len(all), "pageInfo": harness.Obj{"hasNextPage": c.Mode == "loop" || start+len(items) < len(all), "endCursor": end}}
	case "berths":
		return fake.Window(many(5, berth), fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 20))
	case "crew":
		all := many(5, people)
		start, _ := strconv.Atoi(strings.TrimPrefix(fake.Str(c.Args, "cursor"), "c"))
		items := fake.Window(all, start, fake.Int(c.Args, "limit", 2))
		var next any
		if start+len(items) < len(all) {
			next = fmt.Sprint("c", start+len(items))
		}
		return harness.Obj{"items": items, "nextCursor": next, "total": len(all)}
	}
	all := many(5, func(i int) harness.Obj {
		return harness.Obj{"id": fmt.Sprint("f", i), "code": fmt.Sprint("F-", i), "hazardous": false}
	})
	size, page := fake.Int(c.Args, "pageSize", 10), fake.Int(c.Args, "pageNo", 1)
	return harness.Obj{"rows": fake.Window(all, (page-1)*size, size), "totalPages": (len(all) + size - 1) / size, "page": page}
}

func Resolve(c *harness.Call) any {
	if raw, ok := harness.RawMode(c); ok {
		return raw
	}
	if mode, code, _ := strings.Cut(c.Mode, " "); mode == "refuse" {
		return harness.Err("the harbor says no", code)
	}
	id := fake.Str(c.Args, "id")
	switch c.Field {
	case "vessels", "berths", "crew", "manifests":
		return lists(c)
	case "vessel":
		return vessel(id, 1)
	case "createVessel":
		return vessel("v7", 7)
	case "asset":
		return vessel(id, 1)
	case "moveVessel", "assignCaptain":
		return vessel(fake.Str(c.Args, "vesselId"), 1)
	case "oldSearch":
		return []any{Door, Bridge}
	case "scrapVessels":
		ids, _ := c.Args["ids"].([]any)
		return many(len(ids), func(i int) harness.Obj { return vessel(fmt.Sprint(ids[i-1]), i) })
	case "deleteVessel", "setPin":
		return true
	case "berth":
		return berth(1)
	case "harborBySlug":
		if fake.Str(c.Args, "slug") != "north" {
			return nil
		}
		return berth(3)
	case "me":
		return people(1)
	case "voyage":
		return harness.Obj{"id": id, "from": "Kiel", "to": "Oslo", "departsAt": "2026-12-24T08:00:00Z", "vessel": vessel("v1", 1), "legs": []any{harness.Obj{"order": 1, "port": "Kiel"}}}
	case "settings":
		return []any{harness.Obj{"key": "HOST", "value": "h.example.com", "secret": false}, harness.Obj{"key": "DOOR", "value": Door, "secret": true}}
	case "setSetting":
		return harness.Obj{"key": c.Args["key"], "value": Door, "secret": true}
	case "boardingPasses":
		return []any{harness.Obj{"id": "p1", "name": "gate", "phrase": Pass, "createdAt": "2026-12-20T10:00:00Z"}}
	case "login":
		return harness.Obj{"id": "p2", "name": "login", "phrase": Pass, "createdAt": "2026-12-20T10:00:00Z"}
	case "importManifest", "closeHarbor", "deleteSetting":
		return harness.Obj{"ok": true, "id": "r1"}
	case "weather":
		return harness.Obj{"tempC": json.Number("4.50"), "wind": 3, "text": "Regen", "at": "2026-12-23T00:00:00Z"}
	case "func":
		return fake.Int(c.Args, "range", 0)
	case "count":
		return c.Vars["min"]
	case "setMeta":
		return c.Vars["meta"]
	case "case":
		return fake.Str(c.Args, "case")
	case "ping", "describe", "help", "report":
		return c.Field
	}
	return nil
}
