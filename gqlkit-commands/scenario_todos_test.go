package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// todoResolve answers the mock API's schema (the getting-started guide's
// and the examples' API, copied into the round folders) from memory, as
// mockapi does: five todos of two users, a Relay connection, a union
// search, an always-failing field and a header echo.
func todoResolve(c *scenCall) any {
	users := []obj{
		{"id": "1", "name": "Alice", "email": "alice@example.com", "role": "ADMIN"},
		{"id": "2", "name": "Bob", "email": "bob@example.com", "role": "USER"},
	}
	var todos []obj
	for i, t := range []string{"Write docs", "Review the guide", "Ship it", "Plan the week", "Water plants"} {
		u := users[i%2]
		todo := obj{
			"__typename": "Todo", "id": fmt.Sprint(i + 1), "text": t, "done": i%2 == 1, "priority": i + 1,
			"tags": []any{"demo"}, "user": u, "createdAt": fmt.Sprintf("2026-12-%02dT09:00:00Z", 10+i),
			"metadata": obj{"source": "seed"}, "parent": nil,
		}
		todos = append(todos, todo)
	}
	todos[1]["parent"] = todos[0]
	byID := func(id string) any {
		for _, t := range todos {
			if t["id"] == id {
				return t
			}
		}
		return nil
	}
	filter := func() []obj {
		f, _ := c.Args["filter"].(map[string]any)
		var out []obj
		for _, t := range todos {
			if d, ok := f["done"].(bool); ok && t["done"] != d {
				continue
			}
			if s, ok := f["textContains"].(string); ok && !strings.Contains(t["text"].(string), s) {
				continue
			}
			out = append(out, t)
		}
		return out
	}
	page := func() (int, int) {
		p, _ := c.Args["pagination"].(map[string]any)
		return argInt(p, "offset", 0), argInt(p, "limit", 10)
	}
	switch c.Field {
	case "ping":
		return "pong"
	case "todo":
		return byID(argStr(c.Args, "id"))
	case "todos":
		off, lim := page()
		return anys(window(filter(), off, lim))
	case "todosConnection":
		off, lim := page()
		all := filter()
		var edges []any
		for i, t := range window(all, off, lim) {
			edges = append(edges, obj{"cursor": fmt.Sprintf("c%d", off+i+1), "node": t})
		}
		return obj{"edges": edges, "pageInfo": obj{"hasNextPage": off+lim < len(all), "hasPreviousPage": off > 0, "startCursor": "c1", "endCursor": fmt.Sprintf("c%d", off+len(edges))}, "totalCount": len(all)}
	case "user":
		for _, u := range users {
			if u["id"] == argStr(c.Args, "id") {
				return u
			}
		}
		return nil
	case "users":
		return anys(users)
	case "search":
		var out []any
		term := strings.ToLower(argStr(c.Args, "term"))
		for _, t := range todos {
			if strings.Contains(strings.ToLower(t["text"].(string)), term) {
				out = append(out, t)
			}
		}
		for _, u := range users {
			if strings.Contains(strings.ToLower(u["name"].(string)), term) {
				m := maps.Clone(u)
				m["__typename"] = "User"
				out = append(out, m)
			}
		}
		return out
	case "echo":
		if c.Mode == "echoerr" {
			b, _ := json.Marshal(c.Vars)
			return scenErr("could not handle "+string(b), "BAD_INPUT")
		}
		return argStr(c.Args, "message")
	case "sum":
		return argInt(c.Args, "a", 0) + argInt(c.Args, "b", 0)
	case "serverInfo":
		return obj{"name": "mockapi", "version": "1"}
	case "fail":
		msg, code := argStr(c.Args, "message"), argStr(c.Args, "code")
		if msg == "" {
			msg = "fail called"
		}
		if code == "" {
			code = "MOCK_FAILURE"
		}
		return scenPartial{Errors: []map[string]any{{"message": msg, "path": []any{"fail"}, "extensions": obj{"code": code}}}}
	case "requestHeader":
		if v := c.Header.Get(argStr(c.Args, "name")); v != "" {
			return v
		}
		return nil
	case "node":
		id := argStr(c.Args, "id")
		if strings.HasPrefix(id, "Todo:") {
			return byID(strings.TrimPrefix(id, "Todo:"))
		}
		return nil
	case "createTodo":
		in, _ := c.Args["input"].(map[string]any)
		t := maps.Clone(todos[0])
		t["id"], t["text"], t["done"] = "6", in["text"], false
		if p, ok := in["priority"]; ok {
			t["priority"] = p
		}
		return t
	case "updateTodo":
		t, _ := byID(argStr(c.Args, "id")).(obj)
		if t == nil {
			return nil
		}
		in, _ := c.Args["input"].(map[string]any)
		maps.Copy(t, in)
		return t
	case "deleteTodo":
		if byID(argStr(c.Args, "id")) == nil {
			return scenErr("todo "+argStr(c.Args, "id")+" not found", "NOT_FOUND")
		}
		return true
	case "upsertUser":
		u := obj{"id": "3", "name": argStr(c.Args, "name"), "email": c.Args["email"], "role": argStr(c.Args, "role")}
		if id := argStr(c.Args, "id"); id != "" {
			u["id"] = id
		}
		return u
	case "completeAllTodos":
		return len(todos)
	}
	return nil
}
