package obs_test

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// What the observatory hides.
const (
	Scope   = "larch-meadow"
	Setting = "copper-lantern"
	Robot   = "willow-harbour"
	Code    = "pebble-orchid"
	Fresh   = "thistle-barn"
)

var (
	domes  = []any{harness.Obj{"id": "d1", "name": "North", "heightM": 12.5}, harness.Obj{"id": "d2", "name": "South", "heightM": json.Number("9")}}
	people = []any{harness.Obj{"id": "p1", "name": "Ada", "email": "ada@example.com", "role": "PI"}, harness.Obj{"id": "p2", "name": "Bob", "email": nil, "role": "observer"}}
	scopes = []any{
		harness.Obj{"id": "t1", "name": "Big Eye", "band": "VISIBLE", "apertureM": 8.2, "online": true, "owner": people[0], "dome": domes[0], "installedOn": "2020-03-04", "accessKey": Scope, "serial": 12},
		harness.Obj{"id": "t2", "name": "Dish", "band": "RADIO", "apertureM": 25, "online": false, "owner": nil, "dome": domes[1], "installedOn": nil, "accessKey": nil, "serial": 13},
	}
	nights = []any{
		harness.Obj{"id": "n1", "date": "2026-12-01", "state": "CLOSED", "opensAt": "2026-12-01T18:00:00Z", "notes": "windy", "telescope": scopes[0], "frames": 12},
		harness.Obj{"id": "n2", "date": "2026-12-02", "state": "PLANNED", "opensAt": "2026-12-02T18:00:00Z", "notes": nil, "telescope": scopes[1], "frames": 0},
	}
	budget = harness.Obj{"currency": "EUR", "amount": 1.5}
)

// find is the object whose field has the value, or nil.
func find(list []any, field string, value any) any {
	for _, o := range list {
		if o.(harness.Obj)[field] == value {
			return o
		}
	}
	return nil
}

func target(id string) harness.Obj {
	n := fake.Int(map[string]any{"n": json.Number(strings.TrimPrefix(id, "g"))}, "n", 1)
	return harness.Obj{"id": fmt.Sprintf("g%d", n), "name": fmt.Sprintf("Target %d", n), "magnitude": float64(n) / 2, "ra": "1h", "dec": "+2", "tags": []any{"a", "b"}}
}

// after is where a cursor (a letter and a number) starts.
func after(args map[string]any) int {
	n := 0
	if s := fake.Str(args, "after"); s != "" {
		_, _ = fmt.Sscan(s[1:], &n)
	}
	return n
}

// Resolve is tester A's fake server.
func Resolve(c *harness.Call) any {
	switch c.Field {
	case "telescopes":
		if band := fake.Str(c.Args, "band"); band != "" {
			return []any{find(scopes, "band", band)}
		}
		return scopes
	case "telescope":
		return find(scopes, "id", c.Args["id"])
	case "nights":
		return nights
	case "night":
		return find(nights, "id", c.Args["id"])
	case "people":
		return people
	case "me":
		return people[0]
	case "settings":
		return []any{harness.Obj{"key": "SITE_URL", "value": "https://obs.example.com", "secret": false}, harness.Obj{"key": "DOOR", "value": Setting, "secret": true}, harness.Obj{"key": "EMPTY", "value": nil, "secret": false}}
	case "usageReport":
		return harness.Obj{"generatedAt": "2026-12-20T00:00:00Z", "rows": []any{harness.Obj{"band": "RADIO", "nights": 3, "hours": 20.5}, harness.Obj{"band": "VISIBLE", "nights": 1, "hours": 8}}}
	case "sky":
		return "clear over " + fake.Str(c.Args, "siteId")
	case "credentials":
		return []any{harness.Obj{"id": "c1", "label": "robot", "token": Robot, "codes": []any{Code}, "createdAt": "2026-11-01T00:00:00Z"}}
	case "currentSite":
		return harness.Obj{"id": "site_main", "name": "Main", "heightM": nil}
	case "domeByName":
		return find(domes, "name", c.Args["name"])
	case "seeing":
		return 1.25
	case "fail":
		return harness.Err(fake.Str(c.Args, "message"), fake.Str(c.Args, "code"))
	}
	if v := pages(c); v != nil {
		return v
	}
	return change(c)
}

func pages(c *harness.Call) any {
	switch c.Field {
	case "targets":
		const total = 45
		from := after(c.Args)
		edges := fake.Rows(from, fake.Int(c.Args, "first", 20), total, func(i int) any { return harness.Obj{"node": target(fmt.Sprint(i)), "cursor": fmt.Sprintf("g%d", i)} })
		end := from + len(edges)
		return harness.Obj{"edges": edges, "totalCount": total, "pageInfo": harness.Obj{"hasNextPage": end < total, "endCursor": fmt.Sprintf("g%d", end)}}
	case "frames":
		const total = 23
		from := after(c.Args)
		items := fake.Rows(from, fake.Int(c.Args, "limit", 10), total, func(i int) any {
			return harness.Obj{"id": fmt.Sprintf("f%d", i), "takenAt": "2026-12-01T20:00:00Z", "exposureS": float64(i), "target": target(fmt.Sprint(i)), "meta": harness.Obj{"iso": i}}
		})
		if from+len(items) == total {
			return harness.Obj{"items": items, "nextCursor": nil}
		}
		return harness.Obj{"items": items, "nextCursor": fmt.Sprintf("f%d", from+len(items))}
	case "proposals":
		const total = 12
		size := fake.Int(c.Args, "perPage", 5)
		return harness.Obj{"totalPages": (total + size - 1) / size, "rows": fake.Rows((fake.Int(c.Args, "page", 1)-1)*size, size, total, func(i int) any {
			return harness.Obj{"id": fmt.Sprintf("pr%d", i), "title": fmt.Sprintf("Survey %d", i), "pi": people[i%2], "hours": i, "approved": i%2 == 0, "budget": budget}
		})}
	case "logs":
		return fake.Rows(fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 10), 17, func(i int) any { return fmt.Sprintf("line %d", i) })
	}
	return nil
}

func change(c *harness.Call) any {
	input, _ := c.Args["input"].(map[string]any)
	count := func(name string) int { l, _ := c.Args[name].([]any); return len(l) }
	switch c.Field {
	case "target":
		if fake.Str(c.Args, "id") == "g404" {
			return harness.Err("target g404 does not exist", "record.NOT_FOUND")
		}
		return target(fake.Str(c.Args, "id"))
	case "createTarget", "updateTarget":
		t := target(fake.Str(c.Args, "id"))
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
		if n := find(nights, "id", c.Args["id"]); n != nil {
			return n
		}
		return harness.Err("no night "+fake.Str(c.Args, "id"), "record.NOT_FOUND")
	case "setSetting":
		return harness.Obj{"key": c.Args["key"], "value": c.Args["value"], "secret": true}
	case "deleteSettings":
		return count("keys")
	case "revokeCredentials":
		return count("ids")
	case "submitProposal":
		return harness.Obj{"id": "pr99", "title": input["title"], "pi": people[0], "hours": input["hours"], "approved": false, "budget": budget}
	case "approveProposal":
		return harness.Obj{"id": c.Args["id"], "title": "Survey", "pi": people[0], "hours": 4, "approved": c.Args["dryRun"] != true, "budget": budget}
	case "createCredential":
		return harness.Obj{"id": "c9", "label": c.Args["label"], "token": Fresh, "codes": []any{}, "createdAt": "2026-12-20T00:00:00Z"}
	case "login":
		return fmt.Sprint("session of ", input["user"])
	case "moveTelescope":
		t := harness.Obj{"dome": find(domes, "id", c.Args["domeId"])}
		for k, v := range scopes[0].(harness.Obj) {
			if k != "dome" {
				t[k] = v
			}
		}
		return t
	case "importCatalog":
		return len(strings.Split(strings.TrimSpace(fake.Str(c.Args, "content")), "\n"))
	case "tagFrame":
		return harness.Obj{"id": c.Args["id"], "takenAt": "2026-12-01T20:00:00Z", "exposureS": 1.0, "target": target("g1"), "meta": c.Args["meta"]}
	}
	return harness.Err("not here", "INTERNAL")
}
