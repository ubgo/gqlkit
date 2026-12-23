package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// rowsHook is an after hook that keeps the rows keep says of each page, in
// whatever shape the page has, and drops what else the page holds with bare.
func rowsHook(keep func(id string) bool, bare bool) Hook {
	return func(h *HookCtx) error {
		var data map[string]any
		if err := json.Unmarshal(h.Data, &data); err != nil {
			return err
		}
		filter := func(v any) any {
			return slices.DeleteFunc(v.([]any), func(row any) bool {
				m := row.(map[string]any)
				if node, ok := m["node"].(map[string]any); ok {
					m = node
				}
				return !keep(m["id"].(string))
			})
		}
		for root, v := range data {
			switch page := v.(type) {
			case []any:
				data[root] = filter(page)
			case map[string]any:
				for k, x := range page {
					if _, rows := x.([]any); rows {
						page[k] = filter(x)
					} else if bare {
						delete(page, k)
					}
				}
			}
		}
		b, err := json.Marshal(data)
		h.Data = b
		return err
	}
}

// sizeHook is a before hook that edits the page size a request asks for.
func sizeHook(edit func(vars map[string]any, name string)) Hook {
	return func(h *HookCtx) error {
		for _, name := range []string{"first", "limit", "perPage"} {
			if _, ok := h.Variables[name]; ok {
				edit(h.Variables, name)
			}
		}
		return nil
	}
}

// pagingHookedList is pagingListSized with a hook before and one after every
// request.
func pagingHookedList(t *testing.T, size int) []byte {
	t.Helper()
	l := decodeList(t, pagingListSized(t, size))
	l.Hooks.Before = []commandspec.HookRef{{Hook: "size", Commands: []string{"*"}}}
	l.Hooks.After = []commandspec.HookRef{{Hook: "rows", Commands: []string{"*"}}}
	return listJSON(t, l)
}

// TestHooksNeverEndPagingEarly (class guard, I32 of blind test 7): every
// paging style × what an after hook drops × what a before hook does to the
// page size × --all, --limit × collected, streamed, c.CallAll: a run prints
// every row the hook left, up to the limit, and ends with exit 0. A dropped
// row made a page look short, and so did a smaller page: --all then ended
// after one page with exit 0.
func TestHooksNeverEndPagingEarly(t *testing.T) {
	matrix(t)
	t.Parallel()
	const total = 7
	list := pagingHookedList(t, 2)
	drops := map[string]func(id string) bool{
		"nothing":         func(string) bool { return true },
		"one row":         func(id string) bool { return id != "x1" },
		"a whole page":    func(id string) bool { return id != "x3" && id != "x4" },
		"the first page":  func(id string) bool { return id != "x1" && id != "x2" },
		"every other row": func(id string) bool { return id[1]%2 == 0 },
		"all but the end": func(id string) bool { return id == "x7" },
		"every row":       func(string) bool { return false },
	}
	sizes := map[string]func(vars map[string]any, name string){
		"kept":    func(map[string]any, string) {},
		"smaller": func(vars map[string]any, name string) { vars[name] = 1 },
		"bigger":  func(vars map[string]any, name string) { vars[name] = 3 },
		"removed": func(vars map[string]any, name string) { delete(vars, name) },
		"a text":  func(vars map[string]any, name string) { vars[name] = json.Number("1") },
	}
	for _, style := range pagingStyles {
		for drop, keep := range drops {
			for size, edit := range sizes {
				for _, bare := range []bool{false, true} {
					for _, mode := range []string{"collected", "streamed", "callall"} {
						for _, limit := range []int{0, 1, 3, 20} {
							if mode == "callall" && limit > 0 {
								continue
							}
							e := newEnv(t, list)
							srv := &pagedServer{style: style, total: total, unsaid: 3}
							e.fake.handlers[style] = srv.handle
							every := everyHandler(new(error))
							e.setup = func(a *App) {
								every(a)
								a.Hook("size", sizeHook(edit))
								a.Hook("rows", rowsHook(keep, bare))
							}
							args := []string{style, "--all", "-o", "json"}
							if limit > 0 {
								args = append(args, "--limit", fmt.Sprint(limit))
							}
							e.tty = [3]bool{false, mode == "collected", false}
							if mode == "callall" {
								args = []string{"every", style, "-o", "json"}
							}
							want := slices.DeleteFunc(wantIDs(total), func(id string) bool { return !keep(strings.Trim(id, `"`)) })
							if limit > 0 {
								want = want[:min(limit, len(want))]
							}
							r := e.run("", args...)
							if got := itemIDs(r.stdout); r.code != 0 || !slices.Equal(got, want) {
								t.Errorf("%s, the hook drops %s (page rebuilt: %v), size %s, %s, --limit %d: exit %d, printed %v, want %v %s", style, drop, bare, size, mode, limit, r.code, got, want, r.stderr)
							}
						}
					}
				}
			}
		}
	}
}

// A hook may still mend the server's paging values: one of the wrong kind,
// or null, is read from what the hook left.
func TestHookMayMendPagingValues(t *testing.T) {
	t.Parallel()
	for _, given := range []string{`null`, `"2"`} {
		list := genListWith(t, `scalar Long type Item { id: ID! } type P { rows: [Item!]! pages: Long } type Query { it(page: Int, size: Int): P! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name, m.Paging.PageSize = "acme", 1
			m.Hooks.After = []commandspec.HookRef{{Hook: "mend", Commands: []string{"*"}}}
			return m.Page(m.Field("it"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", TotalPages: ".pages", Limit: "size", Items: ".rows"})
		}))
		e := newEnv(t, list)
		n := 0
		e.fake.handlers["it"] = func(gqlReq) (int, string, map[string]string) {
			n++
			return 200, fmt.Sprintf(`{"data":{"it":{"rows":[{"id":"x%d"}],"pages":%s}}}`, n, given), nil
		}
		e.setup = func(a *App) {
			a.Hook("mend", func(h *HookCtx) error {
				h.Data = json.RawMessage(strings.Replace(string(h.Data), `"pages":`+given, `"pages":2`, 1))
				return nil
			})
		}
		r := e.run("", "it", "--all")
		if got := itemIDs(r.stdout); r.code != 0 || !slices.Equal(got, wantIDs(2)) {
			t.Errorf("pages %s: exit %d, printed %v %s", given, r.code, got, r.stderr)
		}
	}
}

// TestEmptyPagesLeadOn (class guard, I33 of blind test 7): a cursor list
// whose page is empty and gives a new next cursor goes on (a filtered scan
// answers so), one that gives a cursor already read ends there, and a server
// that never stops ends the run with exit 11 after maxIdlePages. The first
// ended with exit 0 and the items before it.
func TestEmptyPagesLeadOn(t *testing.T) {
	t.Parallel()
	list := pagingHookedList(t, 2)
	row := func(ids ...string) []string { return ids }
	for name, c := range map[string]struct {
		pages []edgePage
		args  []string
		want  int
		code  string
		most  int // requests
	}{
		"empty in the middle": {pages: []edgePage{{items: row("x1", "x2"), cursor: "b"}, {cursor: "c"}, {items: row("x3"), cursor: "-"}}, want: 3, most: 3},
		"empty first":         {pages: []edgePage{{cursor: "b"}, {items: row("x1"), cursor: "-"}}, want: 1, most: 2},
		"many empty": {pages: append(slices.Collect(func(yield func(edgePage) bool) {
			for i := range maxIdlePages - 1 {
				if !yield(edgePage{cursor: fmt.Sprint("e", i)}) {
					return
				}
			}
		}), edgePage{items: row("x1"), cursor: "-"}), want: 1, most: maxIdlePages},
		"last gives its own":    {pages: []edgePage{{items: row("x1"), cursor: "b"}, {cursor: "b"}}, want: 1, most: 2},
		"last gives an old one": {pages: []edgePage{{items: row("x1"), cursor: "b"}, {items: row("x2"), cursor: "c"}, {cursor: "b"}}, want: 2, most: 3},
		"started at the end":    {pages: []edgePage{{cursor: "z"}}, args: []string{"--cursor", "z"}, most: 1},
		"never ends":            {code: commandspec.CodePagingCut, most: maxIdlePages},
	} {
		for _, limit := range []bool{false, true} {
			for _, tty := range []bool{false, true} {
				e := newEnv(t, list)
				e.tty = [3]bool{false, tty, false}
				n := 0
				e.fake.handlers["bare"] = func(gqlReq) (int, string, map[string]string) {
					p := edgePage{cursor: fmt.Sprint("n", n)}
					if n < len(c.pages) {
						p = c.pages[n]
					}
					n++
					return 200, `{"data":{"bare":` + p.body("bare") + `}}`, nil
				}
				every := everyHandler(new(error))
				e.setup = func(a *App) {
					every(a)
					a.Hook("size", func(*HookCtx) error { return nil })
					a.Hook("rows", func(*HookCtx) error { return nil })
				}
				args := append([]string{"bare", "--all", "-o", "json"}, c.args...)
				if limit {
					args = append(args, "--limit", "9")
				}
				r := e.run("", args...)
				got := itemIDs(r.stdout)
				exit, code := 0, ""
				if c.code != "" {
					exit = commandspec.ExitPartial
				}
				if r.code != 0 {
					code = r.errLine(t).Code
				}
				if r.code != exit || code != c.code || len(got) != c.want || n != c.most {
					t.Errorf("%s (limit %v, terminal %v): exit %d %q, printed %v after %d requests, want exit %d %q, %d items, %d requests: %s", name, limit, tty, r.code, code, got, n, exit, c.code, c.want, c.most, r.stderr)
				}
			}
		}
	}
	// Rows a hook drops keep no run going for ever either.
	for _, style := range pagingStyles {
		e := newEnv(t, list)
		srv := &pagedServer{style: style, total: 1 << 30}
		e.fake.handlers[style] = srv.handle
		every := everyHandler(new(error))
		e.setup = func(a *App) {
			every(a)
			a.Hook("size", func(*HookCtx) error { return nil })
			a.Hook("rows", rowsHook(func(string) bool { return false }, false))
		}
		if r := e.run("", style, "--all"); r.code != commandspec.ExitPartial || r.errLine(t).Code != commandspec.CodePagingCut || len(srv.sizes) != maxIdlePages {
			t.Errorf("%s with every row dropped: exit %d after %d requests: %s", style, r.code, len(srv.sizes), r.stderr)
		}
	}
}

// TestCapSaysMoreOnlyWhenMoreFollow (class guard, I30 of blind test 7): a
// list of fewer, as many and more items than Paging.MaxItems × page sizes
// that divide it and do not × every style × rows a hook drops: exit 11 only
// where more items follow. A full last page was taken for one before others.
func TestCapSaysMoreOnlyWhenMoreFollow(t *testing.T) {
	t.Parallel()
	const most = 4
	for _, size := range []int{1, 2, 3, 4, 9} {
		list := pagingHookedList(t, size)
		for _, style := range pagingStyles {
			for _, total := range []int{most - 1, most, most + 1, 2 * most} {
				for _, dropped := range []string{"", "x1", "x4"} {
					for _, mode := range []string{"collected", "streamed", "callall"} {
						e := newEnv(t, list)
						e.edit = func(l *commandspec.List) { l.Paging.MaxItems = most }
						srv := &pagedServer{style: style, total: total}
						e.fake.handlers[style] = srv.handle
						every := everyHandler(new(error))
						e.setup = func(a *App) {
							every(a)
							a.Hook("size", func(*HookCtx) error { return nil })
							a.Hook("rows", rowsHook(func(id string) bool { return id != dropped }, false))
						}
						args := []string{style, "--all", "-o", "json"}
						e.tty = [3]bool{false, mode == "collected", false}
						if mode == "callall" {
							args = []string{"every", style, "-o", "json"}
						}
						r := e.run("", args...)
						want := slices.DeleteFunc(wantIDs(total), func(id string) bool { return id == `"`+dropped+`"` })
						code := 0
						if len(want) > most {
							want, code = want[:most], commandspec.ExitPartial
						}
						if got := itemIDs(r.stdout); r.code != code || !slices.Equal(got, want) || code != 0 && r.errLine(t).Code != commandspec.CodePagingCapped {
							t.Errorf("%s, pages of %d, %d items, %q dropped, %s: exit %d, printed %v, want exit %d, %v: %s", style, size, total, dropped, mode, r.code, got, code, want, r.stderr)
						}
					}
				}
			}
		}
	}
}

// TestPageNStartsWherePageNStarts (class guard, I23 of blind test 7): a
// numbered page given with --all, --limit or c.CallAll starts at the row it
// starts at alone, whatever says the API's page size (its schema, a hook's
// default, nothing) and the end of the pages, and from there every item
// comes. --page 3 --all asked for pages of 100 and skipped rows in silence.
func TestPageNStartsWherePageNStarts(t *testing.T) {
	t.Parallel()
	const own, total = 3, 14
	for _, says := range []string{"schema", "hook", "nothing"} {
		for _, end := range []string{"hasMore", "totalPages", "size"} {
			for _, first := range []int{0, 1} {
				size := "Int"
				if says == "schema" {
					size = fmt.Sprintf("Int = %d", own)
				}
				list := genListWith(t, strings.ReplaceAll(pagingEdgesSDL, "perPage: Int", "perPage: "+size), commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name, m.Paging.PageSize = "acme", 5
					every := &commandspec.Command{Name: "every", Kind: commandspec.KindCustom, Summary: "Read every page"}
					every.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"page"}}
					m.Add(every)
					spec := commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: ".rows", Start: &first}
					switch end {
					case "hasMore":
						spec.HasNext = ".hasMore"
					case "totalPages":
						spec.TotalPages = ".totalPages"
					}
					field := map[bool]string{true: "tp", false: "pg"}[end == "totalPages"]
					if says == "hook" {
						a := m.Field(field).Arg("perPage")
						a.Default, a.SendDefault = own, true
					}
					return errors.Join(m.Rename(field, "list"), m.Page(m.Field(field), spec))
				}))
				run := func(args ...string) []string {
					e := newEnv(t, list)
					for _, f := range []string{"pg", "tp"} {
						srv := &pagedServer{style: f, total: total, unsaid: own, zero: first == 0}
						e.fake.handlers[f] = srv.handle
					}
					e.setup = func(a *App) {
						a.Handle("every", func(c *Ctx) error {
							var page int
							_, _ = fmt.Sscan(c.Args[0], &page)
							r, err := c.CallAll("list", map[string]any{"page": page})
							if err != nil {
								return err
							}
							return c.Print(r)
						})
					}
					r := e.run("", args...)
					if r.code != 0 {
						t.Errorf("size from %s, end by %s, pages from %d, %v: exit %d %s", says, end, first, args, r.code, r.stderr)
					}
					return itemIDs(r.stdout)
				}
				for page := first; page < first+7; page++ {
					alone := run("list", "--page", fmt.Sprint(page))
					from := min((page-first)*own, total)
					rest := wantIDs(total)[from:]
					if !slices.Equal(alone, rest[:min(own, len(rest))]) {
						t.Fatalf("the test's server: page %d is %v", page, alone)
					}
					for _, c := range []struct {
						args []string
						want []string
					}{
						{[]string{"list", "--page", fmt.Sprint(page), "--all"}, rest},
						{[]string{"list", "--page", fmt.Sprint(page), "--limit", "2"}, rest[:min(2, len(rest))]},
						{[]string{"list", "--page", fmt.Sprint(page), "--limit", "7"}, rest[:min(7, len(rest))]},
						{[]string{"list", "--page", fmt.Sprint(page), "--all", "--limit", "4"}, rest[:min(4, len(rest))]},
						{[]string{"every", fmt.Sprint(page)}, rest},
					} {
						if got := run(c.args...); !slices.Equal(got, c.want) {
							t.Errorf("size from %s, end by %s, pages from %d, %v: printed %v, want %v", says, end, first, c.args, got, c.want)
						}
					}
				}
			}
		}
	}
}
