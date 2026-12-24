package commands

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// hintTotals are what APIs put beside a page's items, with no plain field on
// the page itself: the field, its types and the server's answer.
var hintTotals = map[string][3]string{
	"pageInfo":     {"pageInfo: PI", "type PI { total: Int hasNextPage: Boolean }", `"pageInfo":{"total":23,"hasNextPage":true}`},
	"info":         {"info: Info", "type Info { count: Int }", `"info":{"count":23}`},
	"meta":         {"meta: Meta", "type Meta { nextCursor: String }", `"meta":{"nextCursor":"c10"}`},
	"next, links":  {"next: Next links: Links", "type Next { cursor: String } type Links { self: Next }", `"next":{"cursor":"c10"},"links":{"self":{"cursor":"c1"}}`},
	"tags beside":  {"info: Info tags: [String!]", "type Info { count: Int }", `"info":{"count":23},"tags":["n23"]`},
	"errors":       {"info: Info errors: [Fault!]", "type Info { count: Int } type Fault { code: String }", `"info":{"count":23},"errors":[{"code":"n23"}]`},
	"users beside": {"info: Info users: [User!]", "type Info { count: Int } type User { id: ID! }", `"info":{"count":23},"users":[{"id":"n23"}]`},
	"nothing":      {"", "", ""},
}

// hintItems are the lists of a page: the field's type, what else the schema
// needs, and how the server writes an item of an id.
var hintItems = map[string][3]string{
	"objects":                  {"[Item!]!", "type Item { id: ID! name: String }", `{"id":%q,"name":"a"}`},
	"objects with objects":     {"[Item]", "type Item { owner: Owner size: Owner } type Owner { id: ID! }", `{"owner":{"id":%q},"size":{"id":"s"}}`},
	"texts":                    {"[String!]!", "", "%q"},
	"lists of objects":         {"[[Item!]]", "type Item { id: ID! }", `[{"id":%q}]`},
	"lists, objects in them":   {"[[Item!]!]!", "type Item { owner: Owner } type Owner { id: ID! }", `[{"owner":{"id":%q}}]`},
	"edges":                    {"[Edge!]!", "type Edge { cursor: String! node: Item } type Item { id: ID! }", `{"cursor":"c","node":{"id":%q}}`},
	"edges of objects":         {"[Edge!]!", "type Edge { node: Item } type Item { owner: Owner } type Owner { id: ID! }", `{"node":{"owner":{"id":%q}}}`},
	"one of two types":         {"[Item!]!", "type A { id: ID! } type B { id: ID! } union Item = A | B", `{"__typename":"A","id":%q}`},
	"objects with lists first": {"[Item!]!", "type Item { tags: [String!] owner: Owner } type Owner { id: ID! }", `{"tags":["t-%[1]s"],"owner":{"id":%[1]q}}`},
}

var (
	hintFrom    = regexp.MustCompile(`From: ("(?:[^"\\]|\\.)*")|From = ("(?:[^"\\]|\\.)*")`)
	hintColumns = regexp.MustCompile(`commandspec\.Columns\("([^"]+)"\)`)
	hintPart    = regexp.MustCompile(`(\w+): "([^"]*)"`)
)

// actOnHint does what the line of a table or paging hint says.
func actOnHint(m *commandgen.Model, field, line string) error {
	if strings.Contains(line, "m.Page(") {
		var spec commandspec.PagingSpec
		parts := map[string]*string{"Style": &spec.Style, "Limit": &spec.Limit, "Cursor": &spec.Cursor, "Offset": &spec.Offset, "Next": &spec.Next, "HasNext": &spec.HasNext, "Items": &spec.Items}
		for _, p := range hintPart.FindAllStringSubmatch(line, -1) {
			*parts[p[1]] = p[2]
		}
		return m.Page(m.Field(field), spec)
	}
	c := m.Field(field)
	if c.Output == nil {
		c.Output = &commandspec.CommandOutput{}
	}
	if s := hintFrom.FindStringSubmatch(line); s != nil {
		c.Output.From = strings.Trim(s[1]+s[2], `"`)
	}
	if s := hintColumns.FindStringSubmatch(line); s != nil {
		c.Output.Columns = commandspec.Columns(s[1])
	}
	return nil
}

// TestAHintedTableShowsTheItems (blind test 9, K6): the line of a page's
// table hint, in a hook, prints the items the server sent and nothing of the
// totals beside them: every list a page may hold, under every name, beside
// every kind of totals, in the page or an object of it, paged or not. Where
// the list that holds the items does not stand out, the hint names the lists
// and gives no line.
func TestAHintedTableShowsTheItems(t *testing.T) {
	matrix(t)
	t.Parallel()
	for items, item := range hintItems {
		t.Run(items, func(t *testing.T) {
			t.Parallel()
			given := 0
			for totals, beside := range hintTotals {
				for _, name := range []string{"items", "results", "media", "edges"} {
					switch {
					case name != "edges" && strings.HasPrefix(items, "edges"):
						continue // a connection is known by its fields' names
					case items == "texts" && totals == "users beside" && name != "items" && name != "results":
						continue // the users are the guess, and said to be one
					}
					for _, nested := range []bool{false, true} {
						for _, args := range []string{"", "(limit: Int, offset: Int)"} {
							at := fmt.Sprintf("%s, %s, nested %v, %q", totals, name, nested, args)
							list := name + ": " + item[0]
							answer := fmt.Sprintf(`{%q:[%s,%s]`, name, fmt.Sprintf(item[2], "k1"), fmt.Sprintf(item[2], "k2"))
							inner := ""
							if nested {
								list, inner, answer = "data: Data", "type Data { "+list+" }", `{"data":`+answer+"}"
							}
							if beside[2] != "" {
								answer += "," + beside[2]
							}
							sdl := strings.Join([]string{"type Page { " + beside[0] + " " + list + " }", inner, item[1], beside[1], "type Query { search" + args + ": Page! }"}, "\n")
							if hintedTable(t, at, sdl, name, answer+"}") {
								given++
							}
						}
					}
				}
			}
			if given < 8 {
				t.Errorf("only %d lines tried", given)
			}
		})
	}
}

// hintedTable runs `search -o table` once every line the hints of a schema
// give is in the hook, each after the one before, and reports whether there
// was one.
func hintedTable(t *testing.T, at, sdl, name, answer string) bool {
	t.Helper()
	var lines []string
	app := hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, line := range lines {
			if err := actOnHint(m, "search", line); err != nil {
				return err
			}
		}
		return nil
	})
	paged := false
	for range 3 { // paging, then the columns of its rows, then none
		res, err := buildWith(t, sdl, commandgen.Config{}, app)
		if err != nil {
			t.Errorf("%s: %q: %v\n%s", at, lines, err, sdl)
			return true
		}
		before := len(lines)
		for _, h := range res.Summary.Hints {
			if h.Kind != commandgen.HintTable && h.Kind != commandgen.HintPaging {
				continue
			}
			if _, line, ok := strings.Cut(h.Text, " in a hook: "); ok {
				lines, paged = append(lines, line), paged || h.Kind == commandgen.HintPaging
			} else if !strings.Contains(h.Text, "."+name) {
				t.Errorf("%s: no line, and the list is not named: %s\n%s", at, h.Text, sdl)
			}
		}
		if len(lines) == before {
			break
		}
	}
	if len(lines) == 0 {
		return false
	}
	e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, app))
	e.fake.on("search", answer)
	args := []string{"search", "-o", "table"}
	if paged {
		args = append(args, "--limit", "2")
	}
	r := e.run("", args...)
	if r.code != 0 || !strings.Contains(r.stdout, "k1") || !strings.Contains(r.stdout, "k2") || strings.Contains(r.stdout, "23") || strings.Contains(r.stdout, "c10") {
		t.Errorf("%s: %q\nexit %d, not the items: %q %s", at, lines, r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(sdl, "data: Data") && strings.Contains(r.stdout, "t-k1") {
		t.Errorf("%s: %q\na list for a column, where the rows have a plain field: %q", at, lines, r.stdout)
	}
	return true
}

// TestAHintedTableCanBePaged (blind test 9, K6): the line of a table hint
// stays right once a hook pages the list, before it or after: m.Page makes
// the items the rows, which the line does too. Every list of a page x where
// it is x the order of the two hooks prints the items.
func TestAHintedTableCanBePaged(t *testing.T) {
	t.Parallel()
	for items, item := range hintItems {
		t.Run(items, func(t *testing.T) {
			t.Parallel()
			name := "rows"
			if strings.HasPrefix(items, "edges") {
				name = "edges"
			}
			for _, nested := range []bool{false, true} {
				list, inner, path := name+": "+item[0], "", "."+name
				answer := fmt.Sprintf(`{%q:[%s,%s]`, name, fmt.Sprintf(item[2], "k1"), fmt.Sprintf(item[2], "k2"))
				if nested {
					list, inner, path, answer = "data: Data", "type Data { "+list+" }", ".data."+name, `{"data":`+answer+"}"
				}
				sdl := strings.Join([]string{"type Page { meta: Meta " + list + " }", inner, item[1], "type Meta { nextToken: String total: Int }", "type Query { search(first: Int, startingAfter: String): Page! }"}, "\n")
				page := func(items string) commandgen.Option {
					return hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						return m.Page(m.Field("search"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "startingAfter", Next: ".meta.nextToken", Items: items})
					})
				}
				res, err := buildWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
				if err != nil {
					t.Fatal(err)
				}
				line := ""
				for _, h := range res.Summary.Hints {
					if _, l, ok := strings.Cut(h.Text, " in a hook: "); ok && h.Kind == commandgen.HintTable {
						line = l
					}
				}
				if line == "" {
					if !nested && items != "edges of objects" {
						t.Errorf("no line for\n%s", sdl)
					}
					continue // the hint names the lists the command does not select
				}
				table := hook(func(m *commandgen.Model) error { return actOnHint(m, "search", line) })
				if from := hintFrom.FindStringSubmatch(line); from != nil && strings.Trim(from[1]+from[2], `"`) != path {
					// Its rows are below the list's items: paged by the list,
					// it would read a row where there is none.
					if _, err := buildWith(t, sdl, commandgen.Config{}, table, page(path)); err == nil || !strings.Contains(err.Error(), "in m.Page") {
						t.Errorf("nested %v: %s, paged by %s: %v, want what to do", nested, line, path, err)
					}
					path = strings.Trim(from[1]+from[2], `"`)
				}
				for order, hooks := range map[string][]commandgen.Option{"the line, then the page": {table, page(path)}, "the page, then the line": {page(path), table}} {
					if _, err := buildWith(t, sdl, commandgen.Config{}, hooks...); err != nil {
						t.Errorf("nested %v, %s: %s: %v", nested, order, line, err)
						continue
					}
					e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hooks...))
					e.fake.on("search", answer+`,"meta":{"nextToken":"c10","total":23}}`)
					if r := e.run("", "search", "-o", "table", "--limit", "2"); r.code != 0 || !strings.Contains(r.stdout, "k1") || !strings.Contains(r.stdout, "k2") || strings.Contains(r.stdout, "c10") {
						t.Errorf("nested %v, %s: %s: exit %d, not the items: %q %s", nested, order, line, r.code, r.stdout, r.stderr)
					}
				}
			}
		})
	}
}
