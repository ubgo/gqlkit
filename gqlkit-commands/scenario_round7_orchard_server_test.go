package commands

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func round7Sensor(i int) obj {
	return obj{"id": fmt.Sprintf("s%d", i), "label": fmt.Sprintf("Sensor %d", i), "key": round7SensorKey, "code": json.Number(round7Serial), "online": i%2 == 0}
}

func round7Tree(i int) obj {
	return obj{
		"__typename": "Tree", "id": fmt.Sprintf("t%d", i), "name": fmt.Sprintf("Tree %d", i), "species": []string{"APPLE", "PEAR", "PLUM"}[i%3], "heightCm": 100 + i,
		"price": json.Number("12.3400"), "plantedAt": "2025-01-15T09:30:00Z", "note": nil, "pin": round7TreePin, "sensor": round7Sensor(i), "tags": []any{"a", "b c"}, "meta": obj{"x": 1},
	}
}

func round7Worker() obj {
	return obj{"__typename": "Worker", "id": "u1", "email": "alice@example.com", "role": "ADMIN"}
}

func round7Contract(id string) obj {
	return obj{
		"id": id, "price": json.Number(round7Price + ".10"), "big": json.Number(round7Serial + "546372819"), "terms": obj{"clause": round7Clause, "n": 77001122},
		"codes": []any{round7Code, round7Code + "-2"}, "signed": true, "at": "2031-07-19T11:22:33Z", "buyer": round7Worker(), "lines": []any{obj{"sku": "a", "cost": json.Number("4455667.89")}},
	}
}

// round7Modes are a step's mode, comma separated: on=FIELD (only there),
// page=N (only the field's Nth request), n=ROWS, serial=NUMBER, at=TIME (a tree's), empty, null,
// partial (data with an error), error, gone, hangup, quote (data with
// an error that quotes the variables and the data's secrets).
func round7Modes(c *scenCall) map[string]string {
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

// round7OrchardResolve is tester B's server.
func round7OrchardResolve(c *scenCall) any {
	modes := round7Modes(c)
	has := func(m string) bool { _, ok := modes[m]; return ok }
	total, _ := strconv.Atoi(modes["n"])
	if total == 0 {
		total = 7
	}
	if has("empty") {
		total = -1
	}
	data := round7OrchardData(c, max(total, 0), modes)
	switch {
	case has("null"):
		return nil
	case has("hangup"):
		return scenRaw{HangUp: true}
	case has("error"):
		return scenErr("no such luck", "frost.deep")
	case has("gone"):
		return scenErr("the tree is gone", "tree.gone")
	case has("quote"):
		vars, _ := json.Marshal(c.Vars)
		return scenPartial{Data: data, Errors: []map[string]any{{"message": fmt.Sprintf("cannot do it with %s and %s, %s, %s", vars, round7TreePin, round7SensorKey, round7Serial)}}}
	case has("partial"):
		return scenPartial{Data: data, Errors: []map[string]any{{"message": "one row is missing", "path": []any{c.Field, 0}, "extensions": map[string]any{"code": "tree.FORBIDDEN"}}}}
	}
	return data
}

// round7Rows are the items from+1 to from+size of total.
func round7Rows[T any](total, from, size int, item func(int) T) []any {
	out := []any{}
	for i := from; i < from+size && i < total; i++ {
		out = append(out, item(i+1))
	}
	return out
}

func round7OrchardData(c *scenCall, total int, modes map[string]string) any {
	str := func(name string) string { return argStr(c.Args, name) }
	vault := func(id string) obj {
		serial := json.Number(round7Serial)
		if s := modes["serial"]; s != "" {
			serial = json.Number(s)
		}
		return obj{"id": id, "token": round7Vault, "parts": []any{round7Part, round7Part + "-2"}, "serial": serial, "owner": round7Worker()}
	}
	after, _ := strconv.Atoi(strings.TrimPrefix(str("after"), "c"))
	switch c.Field {
	case "trees":
		edges := round7Rows(total, after, argInt(c.Args, "first", 5), func(i int) obj {
			tree := round7Tree(i)
			if at := modes["at"]; at != "" {
				tree["plantedAt"] = at
			}
			return obj{"cursor": fmt.Sprintf("c%d", i), "node": tree}
		})
		end := after + len(edges)
		return obj{"edges": edges, "pageInfo": obj{"hasNextPage": end < total, "endCursor": fmt.Sprintf("c%d", end)}, "totalCount": total}
	case "tree", "treeCard":
		return round7Tree(1)
	case "plantTree":
		return round7Tree(9)
	case "sensors":
		return round7Rows(total, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 5), round7Sensor)
	case "harvests":
		size := argInt(c.Args, "limit", 5)
		var next any
		if after+size < total {
			next = strconv.Itoa(after + size)
		}
		return obj{"harvests": round7Rows(total, after, size, func(i int) obj {
			return obj{"id": fmt.Sprintf("h%d", i), "crates": i, "pickedOn": "2025-09-01", "picker": "bob"}
		}), "nextCursor": next}
	case "readings":
		page, size := argInt(c.Args, "page", 1), argInt(c.Args, "perPage", 5)
		return obj{"hasMore": page*size < total, "readings": round7Rows(total, (page-1)*size, size, func(i int) obj {
			return obj{"id": fmt.Sprintf("r%d", i), "value": json.Number(fmt.Sprintf("%d.50", i)), "at": "2025-01-15T09:30:00Z", "sensor": round7Sensor(i)}
		})}
	case "settings", "exportSettings":
		return []any{
			obj{"key": "API_URL", "value": "https://api.example.com", "secret": false}, obj{"key": "DOOR", "value": round7Setting, "secret": true}, obj{"key": "LOG_LEVEL", "value": "info", "secret": false},
		}
	case "accessKeys":
		return []any{obj{"id": "k1", "name": "ci", "token": round7KeyToken, "createdAt": "2025-01-15T09:30:00Z"}}
	case "createAccessKey":
		return obj{"id": "k3", "name": str("name"), "token": round7KeyToken, "createdAt": "2025-01-15T09:30:00Z"}
	case "vaultKey":
		return vault(str("id"))
	case "vaultKeys":
		return []any{vault("v1"), vault("v2")}
	case "contract":
		return round7Contract(str("id"))
	case "contracts":
		return []any{round7Contract("ct1"), round7Contract("ct2")}
	case "countTrees":
		return total
	case "tags":
		return []any{"red", "two words", "東京"}
	case "grid":
		return []any{[]any{1, 2}, []any{3, 4}}
	case "search":
		return []any{round7Tree(1), round7Worker()}
	case "stats":
		return obj{"trees": total, "byArea": []any{obj{"area": "north-east", "count": 4}, obj{"area": "south", "count": 3}}, "note": "fine"}
	case "orchardBySlug":
		if str("slug") == "nowhere" {
			return nil
		}
		return obj{"id": "o_" + str("slug"), "slug": str("slug"), "name": str("slug")}
	case "currentOrchard":
		return obj{"id": "o_main", "slug": "main", "name": "Main"}
	case "me", "registerWorker":
		return round7Worker()
	case "removeTree", "deleteHarvest":
		return true
	case "pruneTrees":
		return 3
	case "setSetting":
		return obj{"key": str("key"), "value": c.Args["value"], "secret": true}
	case "rotateSensor":
		x := round7Sensor(1)
		x["key"] = c.Args["key"]
		return x
	case "moveHarvest":
		return obj{"id": str("id"), "crates": 3, "pickedOn": "2025-09-01", "picker": "bob"}
	}
	return nil
}
