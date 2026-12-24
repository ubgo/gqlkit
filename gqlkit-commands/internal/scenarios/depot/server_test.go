package depot_test

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

const day = "2026-12-01T10:00:00Z"

func color(i int) string { return []string{"RED", "GREEN", "BLUE"}[i%3] }

// row is the nth object of a kind; the ids are its letter and n.
func row(kind string, i int) h.Obj {
	id := func(letter string) string { return fmt.Sprintf("%s%d", letter, i) }
	switch kind {
	case "widget":
		return h.Obj{"id": id("w"), "sku": id("SKU-"), "name": fmt.Sprintf("Widget %d", i), "color": color(i), "grams": 250 * i, "tags": []any{"new", color(i)}, "bin": row("bin", i), "updatedAt": day}
	case "bin":
		return h.Obj{"id": id("b"), "code": id("B-"), "full": i%2 == 0, "shelf": row("shelf", 1)}
	case "shelf":
		return h.Obj{"id": id("s"), "code": id("S-"), "rows": 4}
	case "supplier":
		return h.Obj{"id": id("u"), "name": fmt.Sprintf("Acme %d", i), "country": "NL", "email": nil}
	case "order":
		lines := []any{h.Obj{"sku": "SKU-1", "quantity": i}, h.Obj{"sku": "SKU-2", "quantity": 1}}
		return h.Obj{"id": id("o"), "number": 1000 + i, "status": "OPEN", "supplier": row("supplier", 1), "cents": 1250 * i, "lines": lines, "placedAt": day}
	case "shipment":
		return h.Obj{"id": id("h"), "order": row("order", i), "carrier": nil, "status": "MOVING", "dueAt": day}
	case "return":
		return h.Obj{"id": id("r"), "reason": "too red", "approved": false, "widget": row("widget", i)}
	case "carrier":
		return h.Obj{"id": id("c"), "name": fmt.Sprintf("Carrier %d", i), "phone": nil}
	case "label":
		return h.Obj{"id": id("l"), "text": "Handle with care", "copies": 1}
	case "alert":
		return h.Obj{"id": id("a"), "level": "WARNING", "text": "low stock", "seen": false, "at": day}
	case "operator":
		return h.Obj{"id": id("p"), "name": "Alice", "email": "alice@example.com", "role": "PACKER"}
	case "movement":
		return h.Obj{"id": id("m"), "widget": row("widget", i), "from": nil, "to": row("bin", i), "quantity": i, "at": day}
	}
	return nil
}

// plurals are the lists and how many rows each has.
var plurals = map[string]struct {
	kind string
	rows int
}{
	"widgets": {"widget", 9}, "bins": {"bin", 3}, "shelves": {"shelf", 2}, "suppliers": {"supplier", 5}, "orders": {"order", 6}, "shipments": {"shipment", 4},
	"returns": {"return", 1}, "carriers": {"carrier", 2}, "labels": {"label", 3}, "alerts": {"alert", 25}, "operators": {"operator", 1}, "movements": {"movement", 7},
}

// page is a page of a list; without a limit the server gives 3 rows, and
// never more than 5.
func page(c *h.Call, kind string, total int) any {
	list, _ := c.Args["list"].(map[string]any)
	size := min(fake.Int(list, "limit", 3), 5)
	return h.Obj{"rows": fake.Rows(fake.Int(list, "offset", 0), size, total, func(i int) any { return row(kind, i) }), "page": h.Obj{"total": total}}
}

// failure is the answer of a mode "code CODE", "status N", or nil.
func failure(c *h.Call) any {
	if raw, ok := h.RawMode(c); ok && c.Field != "workspaces" {
		return raw
	}
	if code, ok := strings.CutPrefix(c.Mode, "code "); ok && c.Field != "workspaces" {
		return h.Err("the depot says no", code)
	}
	return nil
}

func resolve(c *h.Call) any {
	if f := failure(c); f != nil {
		return f
	}
	if list, ok := plurals[c.Field]; ok {
		return page(c, list.kind, list.rows)
	}
	str := func(name string) string { return fake.Str(c.Args, name) }
	switch c.Field {
	case "me":
		if c.Mode == "nobody" {
			return nil
		}
		return row("operator", 1)
	case "workspaces":
		all := []any{h.Obj{"id": "ws1", "name": "North"}}
		if c.Mode == "two" {
			all = append(all, h.Obj{"id": "ws2", "name": "South"})
		}
		return all
	case "stockSummary":
		bins := []any{h.Obj{"bin": "B-1", "widgets": 3, "grams": 750}, h.Obj{"bin": "B-2", "widgets": 1, "grams": 90}, h.Obj{"bin": "B-3", "widgets": 0, "grams": 0}}
		return h.Obj{"at": day, "total": 4, "byBin": bins, "byColor": h.Obj{"RED": 3, "BLUE": 1}}
	case "trackShipment":
		return []any{"left North", "at sea"}
	case "startCount":
		return h.Obj{"id": "count1", "state": "RUNNING", "done": 0}
	case "countStatus": // done at the third look
		state := map[bool]string{true: "DONE", false: "RUNNING"}[c.N >= 3]
		if c.Mode == "fails" {
			state = "FAILED"
		}
		return h.Obj{"id": str("id"), "state": state, "done": c.N * 10}
	case "countResult":
		return h.Obj{"counted": 42, "missing": []any{"SKU-7"}}
	case "ackAlerts":
		ids, _ := c.Args["ids"].([]any)
		return len(ids)
	case "tidyBins":
		return 2
	case "moveWidget":
		return row("movement", 1)
	case "tagWidget":
		w := row("widget", 1)
		w["tags"] = c.Args["tags"]
		return w
	case "closeOrder", "cancelOrder":
		o := row("order", 1)
		o["status"] = map[string]string{"closeOrder": "CLOSED", "cancelOrder": "CANCELLED"}[c.Field]
		return o
	case "receiveShipment", "assignCarrier":
		return row("shipment", 1)
	case "approveReturn":
		r := row("return", 1)
		r["approved"] = c.Args["approved"]
		return r
	case "printLabel":
		return row("label", 1)
	case "inviteOperator", "setOperatorRole":
		o := row("operator", 2)
		o["role"] = c.Args["role"]
		return o
	case "removeOperator":
		return true
	}
	if strings.HasPrefix(c.Field, "delete") {
		return true
	}
	if kind, ok := strings.CutPrefix(c.Field, "create"); ok {
		return row(strings.ToLower(kind), 8)
	}
	if str("id") == "none" {
		return nil
	}
	return row(c.Field, 1)
}
