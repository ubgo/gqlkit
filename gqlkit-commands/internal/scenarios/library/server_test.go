package library_test

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func theBooks() []harness.Obj {
	var out []harness.Obj
	for i, t := range []string{"Dune", "Cosmos", "Odyssey", "Ulysses", "Origins", "Leaves", "Beowulf"} {
		out = append(out, harness.Obj{"id": fmt.Sprintf("b%d", i+1), "title": t, "genre": []string{"FICTION", "SCIENCE", "POETRY", "FICTION", "SCIENCE", "POETRY", "HISTORY"}[i], "year": 1950 + i*10})
	}
	return out
}

func Resolve(c *harness.Call) any {
	books := theBooks()
	members := []harness.Obj{}
	for i := 1; i <= 4; i++ {
		members = append(members, harness.Obj{"id": fmt.Sprintf("m%d", i), "name": []string{"Ann", "Ben", "Cid", "Dee"}[i-1],
			"email": fmt.Sprintf("reader%d@example.com", i), "role": "READER", "apiKey": fmt.Sprintf("key-sentinel-m%d", i), "joined": "2026-01-0" + strconv.Itoa(i) + "T09:00:00Z"})
	}
	loans := []harness.Obj{}
	for i := 1; i <= 6; i++ {
		loans = append(loans, harness.Obj{"id": fmt.Sprintf("l%d", i), "bookId": fmt.Sprintf("b%d", i), "memberId": fmt.Sprintf("m%d", (i%2)+1),
			"status": []string{"ACTIVE", "OVERDUE", "RETURNED"}[i%3], "due": fmt.Sprintf("2026-12-%02d", 20+i)})
	}
	switch c.Field {
	case "books":
		var picked []harness.Obj
		for _, b := range books {
			if g := fake.Str(c.Args, "genre"); g == "" || b["genre"] == g {
				picked = append(picked, b)
			}
		}
		first := fake.Int(c.Args, "first", 3)
		if first > 3 {
			return harness.Err("first takes at most 3", "BAD_REQUEST")
		}
		return fake.RelayPage(picked, first, fake.Str(c.Args, "after"))
	case "book":
		switch id := fake.Str(c.Args, "id"); id {
		case "b401":
			return harness.Raw{Status: 401, Body: `{"message":"no token"}`}
		case "b403":
			return harness.Err("not allowed", "auth.FORBIDDEN_SHELF")
		case "b404":
			return harness.Err("no such book", "book.NOT_FOUND")
		case "b409":
			return harness.Err("the book is being edited", "CONFLICT")
		case "b429":
			return harness.Raw{Status: 429, Body: "slow down", Type: "text/plain"}
		case "b500":
			return harness.Raw{Status: 500, Body: "<html>oops</html>", Type: "text/html"}
		case "b502":
			return harness.Raw{Status: 502, Body: "bad gateway", Type: "text/plain"}
		case "b70":
			return harness.Err("the library card ran out", "card_expired")
		case "bweird":
			return harness.Raw{Status: 200, Body: `{"oops":true}`}
		case "bpart":
			return harness.Partial{Data: books[0], Errors: []map[string]any{{"message": "year unknown", "path": []any{"book", "year"}}}}
		default:
			for _, b := range books {
				if b["id"] == id {
					return b
				}
			}
			return nil
		}
	case "booksByIds":
		var out []any
		ids, _ := c.Args["ids"].([]any)
		for _, id := range ids {
			for _, b := range books {
				if b["id"] == id {
					out = append(out, b)
				}
			}
		}
		return out
	case "loans":
		var picked []harness.Obj
		for _, l := range loans {
			if s := fake.Str(c.Args, "status"); s == "" || l["status"] == s {
				picked = append(picked, l)
			}
		}
		return harness.Obj{"items": fake.Anys(fake.Window(picked, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 4))), "total": len(picked)}
	case "members":
		ms := members
		if lim := fake.Int(c.Args, "limit", -1); lim >= 0 {
			ms = fake.Window(ms, 0, lim)
		}
		return fake.RelayPage(ms, fake.Int(c.Args, "first", 2), fake.Str(c.Args, "after"))
	case "member":
		for _, m := range members {
			if m["id"] == fake.Str(c.Args, "id") {
				return m
			}
		}
		return nil
	case "branches":
		return []any{harness.Obj{"id": "br1", "name": "Central", "opens": "09:00"}, harness.Obj{"id": "br2", "name": "North Hill", "opens": "10:00"}}
	case "stats":
		return 42
	case "registerMember":
		m := maps.Clone(members[0])
		m["id"], m["name"] = "m9", fake.Str(c.Args, "name")
		return m
	case "createBranch":
		return harness.Obj{"id": "br9", "name": "New", "opens": "08:00"}
	case "deleteBranch", "deleteLoan":
		return true
	case "renewLoans":
		return 2
	case "exportCatalog":
		return "exported"
	}
	return nil
}
