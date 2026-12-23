package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// callAllSDL has an offset-paged list and a cursor-paged one, 25 users each,
// and a query that is not paged.
const callAllSDL = `
type User { id: ID! role: String! }
type UserPage { items: [User!]! totalCount: Int! }
type UserEdge { node: User! }
type UserConnection { edges: [UserEdge!]! next: String }
type Query {
  users(limit: Int, offset: Int): UserPage!
  members(first: Int, after: String): UserConnection!
  me: User!
}
`

// callAllEnv is an app over callAllSDL whose custom `user stats` command
// runs stats.
func callAllEnv(t *testing.T, stats func(c *Ctx) error) *env {
	t.Helper()
	e := newEnv(t, genList(t, callAllSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if err := m.Page(m.Field("users"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"}); err != nil {
			return err
		}
		if err := m.Page(m.Field("members"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: "[.edges[].node]"}); err != nil {
			return err
		}
		m.Add(&commandspec.Command{Name: "user stats", Kind: commandspec.KindCustom, Summary: "Count users",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	})))
	const total = 25
	user := func(i int) string { return fmt.Sprintf(`{"id":"u%d","role":"MEMBER"}`, i) }
	e.fake.handlers["users"] = func(r gqlReq) (int, string, map[string]string) {
		limit, offset := num(r.Variables["limit"], 20), num(r.Variables["offset"], 0)
		var items []string
		for i := offset; i < min(offset+limit, total); i++ {
			items = append(items, user(i))
		}
		return 200, `{"data":{"users":{"items":[` + strings.Join(items, ",") + `],"totalCount":25}}}`, nil
	}
	e.fake.handlers["members"] = func(r gqlReq) (int, string, map[string]string) {
		first, after := num(r.Variables["first"], 20), 0
		if s, ok := r.Variables["after"].(string); ok {
			after, _ = strconv.Atoi(s)
		}
		var edges []string
		for i := after; i < min(after+first, total); i++ {
			edges = append(edges, `{"node":`+user(i)+`}`)
		}
		next := "null"
		if after+first < total {
			next = `"` + strconv.Itoa(after+first) + `"`
		}
		return 200, `{"data":{"members":{"edges":[` + strings.Join(edges, ",") + `],"next":` + next + `}}}`, nil
	}
	e.fake.on("me", `{"id":"u0","role":"ADMIN"}`)
	e.setup = func(a *App) { a.Handle("user stats", stats) }
	return e
}

// num is a JSON number variable as an int, or def when it is not set.
func num(v any, def int) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return def
}

// TestCallAllFollowsEveryPage (B9): a handler gets every item of a paged
// generated command with c.CallAll, through the command's own paging (an
// offset page and a cursor connection), with no paging code of its own;
// c.Call still sends one request. Under --dry-run CallAll prints the
// first page's request and returns nil; a command that is not paged is
// an internal error. The blind test's `user stats` counted 20 of 25 users
// because c.Call returned the first page and the guide did not say so.
func TestCallAllFollowsEveryPage(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"user list", "member list"} {
		var got, first int
		e := callAllEnv(t, func(c *Ctx) error {
			res, err := c.CallAll(name, nil)
			if err != nil || res == nil {
				return err
			}
			var items []map[string]any
			if err := res.Decode(&items); err != nil {
				return err
			}
			got = len(items)
			one, err := c.Call(name, nil)
			if err != nil {
				return err
			}
			var page any
			if err := one.Decode(&page); err != nil {
				return err
			}
			b, _ := json.Marshal(page)
			first = strings.Count(string(b), `"id"`)
			return c.Print(map[string]int{"users": got})
		})
		if r := e.run("", "user", "stats"); r.code != 0 || got != 25 || first != 20 {
			t.Errorf("%s: exit %d, CallAll got %d items (want 25), Call %d (want 20): %s", name, r.code, got, first, r.stderr)
		}

		before := len(e.fake.requests())
		r := e.run("", "user", "stats", "--dry-run")
		if r.code != 0 || len(e.fake.requests()) != before || !strings.Contains(r.stdout, `"operation"`) {
			t.Errorf("%s --dry-run: exit %d, sent %d: %s %s", name, r.code, len(e.fake.requests())-before, r.stdout, r.stderr)
		}
	}

	var err error
	var me string
	e := callAllEnv(t, func(c *Ctx) error { _, err = c.CallAll(me, nil); return err })
	for _, c := range decodeList(t, e.list).Commands {
		if c.Field == "me" {
			me = c.Name
		}
	}
	r := e.run("", "user", "stats")
	var ce *Error
	if r.code != 1 || !errors.As(err, &ce) || ce.Code != "internal" || !strings.Contains(ce.Message, "not paged") {
		t.Errorf("CallAll of a command that is not paged: exit %d, %v", r.code, err)
	}
}
