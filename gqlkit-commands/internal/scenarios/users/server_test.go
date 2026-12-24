package users_test

import (
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// theUsers are the server's 25 users.
func theUsers() []harness.Obj {
	var users []harness.Obj
	for i := 1; i <= 25; i++ {
		id := fmt.Sprintf("u%d", i)
		role := []string{"MEMBER", "MEMBER", "VIEWER", "MEMBER", "ADMIN"}[i%5]
		var addr any = harness.Obj{"street": fmt.Sprintf("%d Main St", i), "city": "Springfield"}
		if i == 2 {
			addr = nil
		}
		users = append(users, harness.Obj{
			"id": id, "name": []string{"Alice", "Bob", "Carol", "Dave", "Erin"}[(i-1)%5] + fmt.Sprint(i),
			"email": fmt.Sprintf("user%d@example.com", i), "role": role, "apiKey": "apikey-sentinel-" + id,
			"address": addr, "phones": []any{harness.Obj{"kind": "home", "number": fmt.Sprintf("555-01%02d", i)}},
			"createdAt": fmt.Sprintf("2026-11-%02dT10:00:00Z", i),
		})
	}
	return users
}

// Resolve answers from 25 users, two teams, and an id for every kind of failure.
func Resolve(c *harness.Call) any {
	users := theUsers()
	switch c.Field {
	case "users":
		var picked []harness.Obj
		for _, u := range users {
			if r := fake.Str(c.Args, "role"); r != "" && u["role"] != r {
				continue
			}
			if after := fake.Str(c.Args, "createdAfter"); after != "" && u["createdAt"].(string) <= after {
				continue
			}
			picked = append(picked, u)
		}
		page := fake.Window(picked, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 20))
		return harness.Obj{"items": fake.Anys(page), "totalCount": len(picked)}
	case "user", "setApiKey":
		id := fake.Str(c.Args, "id")
		switch id {
		case "u404":
			return harness.Err("no user u404", "user.NOT_FOUND")
		case "u403":
			return harness.Err("not yours", "user.FORBIDDEN.read")
		case "u429":
			return harness.Err("slow down", "SLOW_DOWN")
		case "u-weird":
			return harness.Err("something odd", "WEIRD")
		case "u503":
			return harness.Raw{Status: 503, Body: "<html>down</html>", Type: "text/html"}
		case "u401":
			return harness.Raw{Status: 401, Body: `{"code":"TOKEN_EXPIRED","message":"sign in again"}`}
		case "u-null":
			return nil
		case "u-partial":
			return harness.Partial{Data: users[0], Errors: []map[string]any{{"message": "the address service is down", "path": []any{"user", "address"}}}}
		}
		for _, u := range users {
			if u["id"] == id {
				return u
			}
		}
		return nil
	case "userCount":
		return 25
	case "dailyReport":
		return "report of " + fake.Str(c.Args, "day")
	case "teams":
		return []any{harness.Obj{"slug": "core", "name": "Core"}, harness.Obj{"slug": "web", "name": "Web"}}
	case "createUser":
		in, _ := c.Args["input"].(map[string]any)
		u := users[0]
		u["id"], u["name"] = "u100", in["name"]
		return u
	case "deleteUser", "deleteTeam", "inviteUser":
		return true
	}
	return nil
}
