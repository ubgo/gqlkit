package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// twoPageSDL: a cursor-paged list of two pages.
const twoPageSDL = `
type Item { id: ID! }
type ItemPage { items: [Item!]! next: String }
type Query { items(first: Int, after: String): ItemPage! }
`

// twoPageEnv answers the first page with a and a next cursor, the second
// with b and none; replace or wrap the list command with mode.
func twoPageEnv(t *testing.T, mode string) *env {
	t.Helper()
	list := genList(t, twoPageSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		c := m.Field("items")
		if mode != "" {
			c.Custom = &commandspec.CustomSpec{Mode: mode}
		}
		return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"})
	}))
	e := newEnv(t, list)
	e.fake.handlers["items"] = func(r gqlReq) (int, string, map[string]string) {
		if r.Variables["after"] == "c2" {
			return 200, `{"data":{"items":{"items":[{"id":"b"}],"next":null}}}`, nil
		}
		return 200, `{"data":{"items":{"items":[{"id":"a"}],"next":"c2"}}}`, nil
	}
	return e
}

// ids are the ids of a printed list.
func ids(t *testing.T, out string) string {
	t.Helper()
	var items []struct{ ID string }
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("not a JSON list: %q", out)
	}
	var s []string
	for _, it := range items {
		s = append(s, it.ID)
	}
	return strings.Join(s, " ")
}

// --all --dry-run prints the first request a real run sends, with its
// page size: v0.1.2 printed the variables before paging (no first).
func TestPagedDryRunShowsTheFirstPage(t *testing.T) {
	t.Parallel()
	e := twoPageEnv(t, "")
	r := e.run("", "item", "list", "--all", "--dry-run")
	if got := dryVar(t, r, "first"); got != float64(100) {
		t.Errorf("--all --dry-run sent first %v, want the page size 100: %s", got, r.stdout)
	}
	if r := e.run("", "item", "list", "--limit", "3", "--dry-run"); dryVar(t, r, "first") != float64(3) {
		t.Errorf("--limit 3 --dry-run: %s", r.stdout)
	}
}

// A replaced command's Ctx.Call of itself pages with --all and stops at
// --limit, as the generated command does: v0.1.2 sent one request and
// ignored both flags, which the command still showed.
func TestReplacedCommandCallPages(t *testing.T) {
	t.Parallel()
	e := twoPageEnv(t, commandspec.ModeReplace)
	e.setup = func(a *App) {
		a.Handle("item list", func(c *Ctx) error {
			res, err := c.Call("item list", nil)
			if err != nil || res == nil {
				return err
			}
			return c.Print(res)
		})
	}
	if r := e.run("", "item", "list", "--all", "--json"); r.code != 0 || ids(t, r.stdout) != "a b" {
		t.Errorf("--all through Call: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	// One request holds --limit 1: the page as the generated command
	// prints it, asked with first: 1.
	if r := e.run("", "item", "list", "--limit", "1", "--json"); r.code != 0 || r.stdout != `{"items":[{"id":"a"}],"next":"c2"}`+"\n" {
		t.Errorf("--limit 1 through Call: exit %d %q", r.code, r.stdout)
	}
	reqs := e.fake.requests()
	if last := reqs[len(reqs)-1]; last.Variables["first"] != float64(1) {
		t.Errorf("--limit 1 through Call sent first %v", last.Variables["first"])
	}
}

// A wrapper gets the items of every page from next() under --all and
// prints what it returns: v0.1.2 printed the pages itself and gave the
// wrapper nil, so the wrapper's output never showed.
func TestWrapperSeesThePagedAnswer(t *testing.T) {
	t.Parallel()
	e := twoPageEnv(t, commandspec.ModeWrap)
	var got int
	e.setup = func(a *App) {
		a.Wrap("item list", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
			res, err := next()
			if err != nil || res == nil {
				return res, err
			}
			var items []any
			if err := res.Decode(&items); err != nil {
				return nil, err
			}
			got = len(items)
			return res, nil
		})
	}
	if r := e.run("", "item", "list", "--all", "--json"); r.code != 0 || ids(t, r.stdout) != "a b" {
		t.Errorf("--all through a wrapper: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	if got != 2 {
		t.Errorf("the wrapper saw %d items, want 2", got)
	}
}
