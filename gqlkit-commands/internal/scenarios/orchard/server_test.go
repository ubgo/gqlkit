package orchard_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// What the orchard hides: a tree's pin, a sensor's key, a stored setting, an
// access key, and the vault's and a contract's fields.
const (
	TreePin   = "cedar-lantern"
	SensorKey = "quiet-harbor"
	Setting   = "brass kettle$1"
	KeyToken  = "copper-field"
	Vault     = "amber-canyon"
	Part      = "north-meadow"
	Serial    = "918273645"
	Price     = "1234567"
	Clause    = "hollow-reed"
	Code      = "stone-ferry"
)

func sensor(i int) harness.Obj {
	return harness.Obj{"id": fmt.Sprintf("s%d", i), "label": fmt.Sprintf("Sensor %d", i), "key": SensorKey, "code": json.Number(Serial), "online": i%2 == 0}
}

func theTree(i int) harness.Obj {
	return harness.Obj{
		"__typename": "Tree", "id": fmt.Sprintf("t%d", i), "name": fmt.Sprintf("Tree %d", i), "species": []string{"APPLE", "PEAR", "PLUM"}[i%3], "heightCm": 100 + i,
		"price": json.Number("12.3400"), "plantedAt": "2025-01-15T09:30:00Z", "note": nil, "pin": TreePin, "sensor": sensor(i), "tags": []any{"a", "b c"}, "meta": harness.Obj{"x": 1},
	}
}

func worker() harness.Obj {
	return harness.Obj{"__typename": "Worker", "id": "u1", "email": "alice@example.com", "role": "ADMIN"}
}

func contract(id string) harness.Obj {
	return harness.Obj{
		"id": id, "price": json.Number(Price + ".10"), "big": json.Number(Serial + "546372819"), "terms": harness.Obj{"clause": Clause, "n": 77001122},
		"codes": []any{Code, Code + "-2"}, "signed": true, "at": "2031-07-19T11:22:33Z", "buyer": worker(), "lines": []any{harness.Obj{"sku": "a", "cost": json.Number("4455667.89")}},
	}
}

// theModes are a step's mode, comma separated: on=FIELD (only there),
// page=N (only the field's Nth request), n=ROWS, serial=NUMBER, at=TIME (a tree's), empty, null,
// partial (data with an error), error, gone, hangup, quote (data with
// an error that quotes the variables and the data's secrets).
func theModes(c *harness.Call) map[string]string {
	modes := map[string]string{}
	for _, m := range strings.Split(c.Mode, ",") {
		name, value, _ := strings.Cut(m, "=")
		modes[name] = value
	}
	on, page := modes["on"], modes["page"]
	lookup := c.Field == "currentOrchard" || c.Field == "orchardBySlug" || c.Field == "me"
	if on != "" && on != c.Field || on == "" && lookup || page != "" && page != strconv.Itoa(c.N) {
		return map[string]string{"n": modes["n"]}
	}
	return modes
}

// Resolve is tester B's server.
func Resolve(c *harness.Call) any {
	modes := theModes(c)
	has := func(m string) bool { _, ok := modes[m]; return ok }
	total, _ := strconv.Atoi(modes["n"])
	if total == 0 {
		total = 7
	}
	if has("empty") {
		total = -1
	}
	data := theData(c, max(total, 0), modes)
	switch {
	case has("null"):
		return nil
	case has("hangup"):
		return harness.Raw{HangUp: true}
	case has("error"):
		return harness.Err("no such luck", "frost.deep")
	case has("gone"):
		return harness.Err("the tree is gone", "tree.gone")
	case has("quote"):
		vars, _ := json.Marshal(c.Vars)
		return harness.Partial{Data: data, Errors: []map[string]any{{"message": fmt.Sprintf("cannot do it with %s and %s, %s, %s", vars, TreePin, SensorKey, Serial)}}}
	case has("partial"):
		return harness.Partial{Data: data, Errors: []map[string]any{{"message": "one row is missing", "path": []any{c.Field, 0}, "extensions": map[string]any{"code": "tree.FORBIDDEN"}}}}
	}
	return data
}

// rows are the items from+1 to from+size of total.
func rows[T any](total, from, size int, item func(int) T) []any {
	out := []any{}
	for i := from; i < from+size && i < total; i++ {
		out = append(out, item(i+1))
	}
	return out
}

func theData(c *harness.Call, total int, modes map[string]string) any {
	str := func(name string) string { return fake.Str(c.Args, name) }
	vault := func(id string) harness.Obj {
		serial := json.Number(Serial)
		if s := modes["serial"]; s != "" {
			serial = json.Number(s)
		}
		return harness.Obj{"id": id, "token": Vault, "parts": []any{Part, Part + "-2"}, "serial": serial, "owner": worker()}
	}
	after, _ := strconv.Atoi(strings.TrimPrefix(str("after"), "c"))
	switch c.Field {
	case "trees":
		edges := rows(total, after, fake.Int(c.Args, "first", 5), func(i int) harness.Obj {
			tree := theTree(i)
			if at := modes["at"]; at != "" {
				tree["plantedAt"] = at
			}
			return harness.Obj{"cursor": fmt.Sprintf("c%d", i), "node": tree}
		})
		end := after + len(edges)
		return harness.Obj{"edges": edges, "pageInfo": harness.Obj{"hasNextPage": end < total, "endCursor": fmt.Sprintf("c%d", end)}, "totalCount": total}
	case "tree", "treeCard":
		return theTree(1)
	case "plantTree":
		return theTree(9)
	case "sensors":
		return rows(total, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 5), sensor)
	case "harvests":
		size := fake.Int(c.Args, "limit", 5)
		var next any
		if after+size < total {
			next = strconv.Itoa(after + size)
		}
		return harness.Obj{"harvests": rows(total, after, size, func(i int) harness.Obj {
			return harness.Obj{"id": fmt.Sprintf("h%d", i), "crates": i, "pickedOn": "2025-09-01", "picker": "bob"}
		}), "nextCursor": next}
	case "readings":
		page, size := fake.Int(c.Args, "page", 1), fake.Int(c.Args, "perPage", 5)
		return harness.Obj{"hasMore": page*size < total, "readings": rows(total, (page-1)*size, size, func(i int) harness.Obj {
			return harness.Obj{"id": fmt.Sprintf("r%d", i), "value": json.Number(fmt.Sprintf("%d.50", i)), "at": "2025-01-15T09:30:00Z", "sensor": sensor(i)}
		})}
	case "settings", "exportSettings":
		return []any{
			harness.Obj{"key": "API_URL", "value": "https://api.example.com", "secret": false}, harness.Obj{"key": "DOOR", "value": Setting, "secret": true}, harness.Obj{"key": "LOG_LEVEL", "value": "info", "secret": false},
		}
	case "accessKeys":
		return []any{harness.Obj{"id": "k1", "name": "ci", "token": KeyToken, "createdAt": "2025-01-15T09:30:00Z"}}
	case "createAccessKey":
		return harness.Obj{"id": "k3", "name": str("name"), "token": KeyToken, "createdAt": "2025-01-15T09:30:00Z"}
	case "vaultKey":
		return vault(str("id"))
	case "vaultKeys":
		return []any{vault("v1"), vault("v2")}
	case "contract":
		return contract(str("id"))
	case "contracts":
		return []any{contract("ct1"), contract("ct2")}
	case "countTrees":
		return total
	case "tags":
		return []any{"red", "two words", "東京"}
	case "grid":
		return []any{[]any{1, 2}, []any{3, 4}}
	case "search":
		return []any{theTree(1), worker()}
	case "stats":
		return harness.Obj{"trees": total, "byArea": []any{harness.Obj{"area": "north-east", "count": 4}, harness.Obj{"area": "south", "count": 3}}, "note": "fine"}
	case "orchardBySlug":
		if str("slug") == "nowhere" {
			return nil
		}
		return harness.Obj{"id": "o_" + str("slug"), "slug": str("slug"), "name": str("slug")}
	case "currentOrchard":
		return harness.Obj{"id": "o_main", "slug": "main", "name": "Main"}
	case "me", "registerWorker":
		return worker()
	case "removeTree", "deleteHarvest":
		return true
	case "pruneTrees":
		return 3
	case "setSetting":
		return harness.Obj{"key": str("key"), "value": c.Args["value"], "secret": true}
	case "rotateSensor":
		x := sensor(1)
		x["key"] = c.Args["key"]
		return x
	case "moveHarvest":
		return harness.Obj{"id": str("id"), "crates": 3, "pickedOn": "2025-09-01", "picker": "bob"}
	}
	return nil
}
