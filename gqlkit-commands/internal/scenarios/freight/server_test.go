package freight_test

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func shipments() []harness.Obj {
	var out []harness.Obj
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("s%d", i)
		var shipper any = harness.Obj{"__typename": "Person", "id": "p1", "name": "Alice"}
		if i%2 == 0 {
			shipper = harness.Obj{"__typename": "Company", "id": "co1", "name": "Widgets Ltd", "apiToken": "cotok-sentinel-" + id}
		}
		out = append(out, harness.Obj{"__typename": "Shipment", "id": id, "reference": "REF-" + id, "status": []string{"DRAFT", "IN_TRANSIT", "DELIVERED"}[i%3],
			"carrier": "FASTCO", "trackingSecret": "trk-sentinel-" + id, "shipper": shipper,
			"label": harness.Obj{"url": "https://example.com/l/" + id, "pdfToken": "pdf-sentinel-" + id}, "createdOn": fmt.Sprintf("2026-12-%02d", i)})
	}
	return out
}

func Resolve(c *harness.Call) any {
	if c.Mode == "echoerr" {
		b, _ := json.Marshal(c.Vars)
		return harness.Err("could not handle "+string(b), "BAD_INPUT")
	}
	if body, ok := strings.CutPrefix(c.Mode, "raw:"); ok {
		return harness.Raw{Body: body}
	}
	ships := shipments()
	switch c.Field {
	case "shipments":
		var picked []harness.Obj
		for _, s := range ships {
			if st := fake.Str(c.Args, "status"); st == "" || s["status"] == st {
				picked = append(picked, s)
			}
		}
		return fake.RelayPage(picked, min(fake.Int(c.Args, "first", 2), 2), fake.Str(c.Args, "after"))
	case "shipment", "node":
		switch id := fake.Str(c.Args, "id"); id {
		case "s404":
			return harness.Err("no shipment", "shipment.NOT_FOUND")
		case "s-carrier":
			return harness.Err("the carrier is down", "carrier.TIMEOUT")
		default:
			for _, s := range ships {
				if s["id"] == id {
					return s
				}
			}
			if id == "w1" {
				return harness.Obj{"__typename": "Warehouse", "id": "w1", "name": "North", "city": "Oslo", "dockCode": "dock-sentinel-w1"}
			}
			return nil
		}
	case "warehouses":
		ws := []harness.Obj{
			{"id": "w1", "name": "North", "city": "Oslo", "dockCode": "dock-sentinel-w1"},
			{"id": "w2", "name": "Sür 🚚", "city": "Izmir", "dockCode": "dock-sentinel-w2"},
			{"id": "w3", "name": "East", "city": "Tallinn", "dockCode": "dock-sentinel-w3"},
		}
		return harness.Obj{"items": fake.Anys(fake.Window(ws, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 10))), "total": len(ws)}
	case "carriers":
		return []any{"FASTCO", "SLOWCO", "AIRCO", "SEACO"}
	case "party":
		if fake.Str(c.Args, "id") == "co1" {
			return harness.Obj{"__typename": "Company", "id": "co1", "name": "Widgets Ltd", "apiToken": "cotok-sentinel-co1"}
		}
		return harness.Obj{"__typename": "Person", "id": "p1", "name": "Alice"}
	case "search":
		return []any{ships[0], harness.Obj{"__typename": "Company", "id": "co1", "name": "Widgets Ltd", "apiToken": "cotok-sentinel-co1"}}
	case "me":
		return harness.Obj{"id": "me1", "name": "Ops", "apiKey": "me-sentinel-key"}
	case "bigNumber":
		return 12345678901234567
	case "ping":
		return "pong"
	case "options":
		b, _ := json.Marshal(c.Vars)
		return string(b)
	case "createShipment":
		return ships[0]
	case "cancelShipment":
		s := ships[0]
		s["id"], s["status"] = fake.Str(c.Args, "id"), "CANCELLED"
		return s
	case "relabel":
		var out []any
		ids, _ := c.Args["ids"].([]any)
		for _, id := range ids {
			out = append(out, harness.Obj{"__typename": "Shipment", "id": id, "reference": "REF-" + fmt.Sprint(id), "status": "DRAFT", "carrier": c.Args["carrier"]})
		}
		return out
	case "setBrokerPin":
		return true
	case "rotateCarrierKey":
		return "rotated"
	case "purgeWarehouse":
		return 3
	case "archive":
		return 9
	}
	return nil
}
