package commands

import (
	"encoding/json"
	"fmt"
	"strings"
)

var (
	round8Domes  = []any{obj{"id": "d1", "name": "North", "heightM": 12.5}, obj{"id": "d2", "name": "South", "heightM": json.Number("9")}}
	round8People = []any{obj{"id": "p1", "name": "Ada", "email": "ada@example.com", "role": "PI"}, obj{"id": "p2", "name": "Bob", "email": nil, "role": "observer"}}
	round8Scopes = []any{
		obj{"id": "t1", "name": "Big Eye", "band": "VISIBLE", "apertureM": 8.2, "online": true, "owner": round8People[0], "dome": round8Domes[0], "installedOn": "2020-03-04", "accessKey": round8Scope, "serial": 12},
		obj{"id": "t2", "name": "Dish", "band": "RADIO", "apertureM": 25, "online": false, "owner": nil, "dome": round8Domes[1], "installedOn": nil, "accessKey": nil, "serial": 13},
	}
	round8Nights = []any{
		obj{"id": "n1", "date": "2026-12-01", "state": "CLOSED", "opensAt": "2026-12-01T18:00:00Z", "notes": "windy", "telescope": round8Scopes[0], "frames": 12},
		obj{"id": "n2", "date": "2026-12-02", "state": "PLANNED", "opensAt": "2026-12-02T18:00:00Z", "notes": nil, "telescope": round8Scopes[1], "frames": 0},
	}
	round8Budget = obj{"currency": "EUR", "amount": 1.5}
)

// round8Find is the object whose field has the value, or nil.
func round8Find(list []any, field string, value any) any {
	for _, o := range list {
		if o.(obj)[field] == value {
			return o
		}
	}
	return nil
}

func round8Target(id string) obj {
	n := argInt(map[string]any{"n": json.Number(strings.TrimPrefix(id, "g"))}, "n", 1)
	return obj{"id": fmt.Sprintf("g%d", n), "name": fmt.Sprintf("Target %d", n), "magnitude": float64(n) / 2, "ra": "1h", "dec": "+2", "tags": []any{"a", "b"}}
}

// round8Rows are the items of a page: a number's letter and number each.
func round8Rows(from, size, total int, row func(i int) any) []any {
	rows := []any{}
	for i := from + 1; i <= total && len(rows) < size; i++ {
		rows = append(rows, row(i))
	}
	return rows
}

// round8After is where a cursor (a letter and a number) starts.
func round8After(args map[string]any) int {
	n := 0
	if s := argStr(args, "after"); s != "" {
		_, _ = fmt.Sscan(s[1:], &n)
	}
	return n
}

// round8ObsResolve is tester A's fake server.
func round8ObsResolve(c *scenCall) any {
	switch c.Field {
	case "telescopes":
		if band := argStr(c.Args, "band"); band != "" {
			return []any{round8Find(round8Scopes, "band", band)}
		}
		return round8Scopes
	case "telescope":
		return round8Find(round8Scopes, "id", c.Args["id"])
	case "nights":
		return round8Nights
	case "night":
		return round8Find(round8Nights, "id", c.Args["id"])
	case "people":
		return round8People
	case "me":
		return round8People[0]
	case "settings":
		return []any{obj{"key": "SITE_URL", "value": "https://obs.example.com", "secret": false}, obj{"key": "DOOR", "value": round8Setting, "secret": true}, obj{"key": "EMPTY", "value": nil, "secret": false}}
	case "usageReport":
		return obj{"generatedAt": "2026-12-20T00:00:00Z", "rows": []any{obj{"band": "RADIO", "nights": 3, "hours": 20.5}, obj{"band": "VISIBLE", "nights": 1, "hours": 8}}}
	case "sky":
		return "clear over " + argStr(c.Args, "siteId")
	case "credentials":
		return []any{obj{"id": "c1", "label": "robot", "token": round8Robot, "codes": []any{round8Code}, "createdAt": "2026-11-01T00:00:00Z"}}
	case "currentSite":
		return obj{"id": "site_main", "name": "Main", "heightM": nil}
	case "domeByName":
		return round8Find(round8Domes, "name", c.Args["name"])
	case "seeing":
		return 1.25
	case "fail":
		return scenErr(argStr(c.Args, "message"), argStr(c.Args, "code"))
	}
	if v := round8ObsPages(c); v != nil {
		return v
	}
	return round8ObsChange(c)
}

func round8ObsPages(c *scenCall) any {
	switch c.Field {
	case "targets":
		const total = 45
		from := round8After(c.Args)
		edges := round8Rows(from, argInt(c.Args, "first", 20), total, func(i int) any { return obj{"node": round8Target(fmt.Sprint(i)), "cursor": fmt.Sprintf("g%d", i)} })
		end := from + len(edges)
		return obj{"edges": edges, "totalCount": total, "pageInfo": obj{"hasNextPage": end < total, "endCursor": fmt.Sprintf("g%d", end)}}
	case "frames":
		const total = 23
		from := round8After(c.Args)
		items := round8Rows(from, argInt(c.Args, "limit", 10), total, func(i int) any {
			return obj{"id": fmt.Sprintf("f%d", i), "takenAt": "2026-12-01T20:00:00Z", "exposureS": float64(i), "target": round8Target(fmt.Sprint(i)), "meta": obj{"iso": i}}
		})
		if from+len(items) == total {
			return obj{"items": items, "nextCursor": nil}
		}
		return obj{"items": items, "nextCursor": fmt.Sprintf("f%d", from+len(items))}
	case "proposals":
		const total = 12
		size := argInt(c.Args, "perPage", 5)
		return obj{"totalPages": (total + size - 1) / size, "rows": round8Rows((argInt(c.Args, "page", 1)-1)*size, size, total, func(i int) any {
			return obj{"id": fmt.Sprintf("pr%d", i), "title": fmt.Sprintf("Survey %d", i), "pi": round8People[i%2], "hours": i, "approved": i%2 == 0, "budget": round8Budget}
		})}
	case "logs":
		return round8Rows(argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 10), 17, func(i int) any { return fmt.Sprintf("line %d", i) })
	}
	return nil
}

func round8ObsChange(c *scenCall) any {
	input, _ := c.Args["input"].(map[string]any)
	count := func(name string) int { l, _ := c.Args[name].([]any); return len(l) }
	switch c.Field {
	case "target":
		if argStr(c.Args, "id") == "g404" {
			return scenErr("target g404 does not exist", "record.NOT_FOUND")
		}
		return round8Target(argStr(c.Args, "id"))
	case "createTarget", "updateTarget":
		t := round8Target(argStr(c.Args, "id"))
		for _, from := range []map[string]any{input, c.Args} {
			for _, k := range []string{"name", "magnitude", "tags"} {
				if v, ok := from[k]; ok && v != nil {
					t[k] = v
				}
			}
		}
		return t
	case "deleteTarget":
		return true
	case "openNight", "closeNight":
		if n := round8Find(round8Nights, "id", c.Args["id"]); n != nil {
			return n
		}
		return scenErr("no night "+argStr(c.Args, "id"), "record.NOT_FOUND")
	case "setSetting":
		return obj{"key": c.Args["key"], "value": c.Args["value"], "secret": true}
	case "deleteSettings":
		return count("keys")
	case "revokeCredentials":
		return count("ids")
	case "submitProposal":
		return obj{"id": "pr99", "title": input["title"], "pi": round8People[0], "hours": input["hours"], "approved": false, "budget": round8Budget}
	case "approveProposal":
		return obj{"id": c.Args["id"], "title": "Survey", "pi": round8People[0], "hours": 4, "approved": c.Args["dryRun"] != true, "budget": round8Budget}
	case "createCredential":
		return obj{"id": "c9", "label": c.Args["label"], "token": round8Fresh, "codes": []any{}, "createdAt": "2026-12-20T00:00:00Z"}
	case "login":
		return fmt.Sprint("session of ", input["user"])
	case "moveTelescope":
		t := obj{"dome": round8Find(round8Domes, "id", c.Args["domeId"])}
		for k, v := range round8Scopes[0].(obj) {
			if k != "dome" {
				t[k] = v
			}
		}
		return t
	case "importCatalog":
		return len(strings.Split(strings.TrimSpace(argStr(c.Args, "content")), "\n"))
	case "tagFrame":
		return obj{"id": c.Args["id"], "takenAt": "2026-12-01T20:00:00Z", "exposureS": 1.0, "target": round8Target("g1"), "meta": c.Args["meta"]}
	}
	return scenErr("not here", "INTERNAL")
}
