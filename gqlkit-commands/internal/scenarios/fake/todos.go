package fake

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Todos answers the mock API's schema (the getting-started guide's and the
// examples' API) from memory, as mockapi does: five todos of two users, a
// Relay connection, a union search, a field that always fails and a header
// echo.
func Todos(c *harness.Call) any {
	d := newTodoData()
	if v, ok := d.read(c); ok {
		return v
	}
	if v, ok := d.change(c); ok {
		return v
	}
	return plainAnswer(c)
}

// todoData are the rows of one request, so that a change stays in it.
type todoData struct{ users, todos []harness.Obj }

func newTodoData() todoData {
	d := todoData{users: []harness.Obj{
		{"id": "1", "name": "Alice", "email": "alice@example.com", "role": "ADMIN"},
		{"id": "2", "name": "Bob", "email": "bob@example.com", "role": "USER"},
	}}
	for i, text := range []string{"Write docs", "Review the guide", "Ship it", "Plan the week", "Water plants"} {
		d.todos = append(d.todos, harness.Obj{
			"__typename": "Todo", "id": fmt.Sprint(i + 1), "text": text, "done": i%2 == 1, "priority": i + 1,
			"tags": []any{"demo"}, "user": d.users[i%2], "createdAt": fmt.Sprintf("2026-12-%02dT09:00:00Z", 10+i),
			"metadata": harness.Obj{"source": "seed"}, "parent": nil,
		})
	}
	d.todos[1]["parent"] = d.todos[0]
	return d
}

// byID is the row of that id, or nil.
func byID(rows []harness.Obj, id string) any {
	for _, r := range rows {
		if r["id"] == id {
			return r
		}
	}
	return nil
}

func (d todoData) filtered(c *harness.Call) []harness.Obj {
	f, _ := c.Args["filter"].(map[string]any)
	var out []harness.Obj
	for _, t := range d.todos {
		if done, ok := f["done"].(bool); ok && t["done"] != done {
			continue
		}
		if s, ok := f["textContains"].(string); ok && !strings.Contains(t["text"].(string), s) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (d todoData) read(c *harness.Call) (any, bool) {
	page, _ := c.Args["pagination"].(map[string]any)
	offset, limit := Int(page, "offset", 0), Int(page, "limit", 10)
	switch c.Field {
	case "todo":
		return byID(d.todos, Str(c.Args, "id")), true
	case "todos":
		return Anys(Window(d.filtered(c), offset, limit)), true
	case "todosConnection":
		all := d.filtered(c)
		var edges []any
		for i, t := range Window(all, offset, limit) {
			edges = append(edges, harness.Obj{"cursor": fmt.Sprintf("c%d", offset+i+1), "node": t})
		}
		info := harness.Obj{"hasNextPage": offset+limit < len(all), "hasPreviousPage": offset > 0, "startCursor": "c1", "endCursor": fmt.Sprintf("c%d", offset+len(edges))}
		return harness.Obj{"edges": edges, "pageInfo": info, "totalCount": len(all)}, true
	case "user":
		return byID(d.users, Str(c.Args, "id")), true
	case "users":
		return Anys(d.users), true
	case "search":
		return d.search(strings.ToLower(Str(c.Args, "term"))), true
	case "node":
		if id, ok := strings.CutPrefix(Str(c.Args, "id"), "Todo:"); ok {
			return byID(d.todos, id), true
		}
		return nil, true
	}
	return nil, false
}

func (d todoData) search(term string) []any {
	var out []any
	for _, t := range d.todos {
		if strings.Contains(strings.ToLower(t["text"].(string)), term) {
			out = append(out, t)
		}
	}
	for _, u := range d.users {
		if strings.Contains(strings.ToLower(u["name"].(string)), term) {
			hit := maps.Clone(u)
			hit["__typename"] = "User"
			out = append(out, hit)
		}
	}
	return out
}

func (d todoData) change(c *harness.Call) (any, bool) {
	input, _ := c.Args["input"].(map[string]any)
	id := Str(c.Args, "id")
	switch c.Field {
	case "createTodo":
		t := maps.Clone(d.todos[0])
		t["id"], t["text"], t["done"] = "6", input["text"], false
		if p, ok := input["priority"]; ok {
			t["priority"] = p
		}
		return t, true
	case "updateTodo":
		t, _ := byID(d.todos, id).(harness.Obj)
		if t == nil {
			return nil, true
		}
		maps.Copy(t, input)
		return t, true
	case "deleteTodo":
		if byID(d.todos, id) == nil {
			return harness.Err("todo "+id+" not found", "NOT_FOUND"), true
		}
		return true, true
	case "upsertUser":
		if id == "" {
			id = "3"
		}
		return harness.Obj{"id": id, "name": Str(c.Args, "name"), "email": c.Args["email"], "role": Str(c.Args, "role")}, true
	case "completeAllTodos":
		return len(d.todos), true
	}
	return nil, false
}

// plainAnswer are the fields that need no rows.
func plainAnswer(c *harness.Call) any {
	switch c.Field {
	case "ping":
		return "pong"
	case "echo":
		if c.Mode == "echoerr" {
			b, _ := json.Marshal(c.Vars)
			return harness.Err("could not handle "+string(b), "BAD_INPUT")
		}
		return Str(c.Args, "message")
	case "sum":
		return Int(c.Args, "a", 0) + Int(c.Args, "b", 0)
	case "serverInfo":
		return harness.Obj{"name": "mockapi", "version": "1"}
	case "fail":
		msg, code := Str(c.Args, "message"), Str(c.Args, "code")
		if msg == "" {
			msg = "fail called"
		}
		if code == "" {
			code = "MOCK_FAILURE"
		}
		failed := harness.Err(msg, code)
		failed.Errors[0]["path"] = []any{"fail"}
		return failed
	case "requestHeader":
		if v := c.Header.Get(Str(c.Args, "name")); v != "" {
			return v
		}
	}
	return nil
}
