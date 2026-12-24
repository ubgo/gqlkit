package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const rawPagesSDL = `
type Key { id: ID! }
type User { id: ID! name: String key: Key! keys: [Key!] }
type Items { items: [User!]! next: String key: Key }
type Rows { data: Data! more: Boolean! key: Key }
type Data { rows: [User!]! }
type Conn { edges: [Edge!]! pageInfo: PageInfo! }
type Edge { node: User! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Query {
  find(first: Int, after: String, offset: Int, page: Int): ANSWER!
}`

// rawPageStyles are the ways of paging: the type of the answer, and a page
// of it that holds rows.
var rawPageStyles = map[string]struct {
	answer string
	spec   commandspec.PagingSpec
	page   func(rows string, last bool) string
}{
	"cursor": {"Items", commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}, func(rows string, last bool) string {
		return fmt.Sprintf(`{"items":%s,"next":%s,"key":{"id":"sesame-0"}}`, rows, map[bool]string{true: "null", false: `"c1"`}[last])
	}},
	"page": {"Rows", commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "first", Page: "page", HasNext: ".more", Items: ".data.rows"}, func(rows string, last bool) string {
		return fmt.Sprintf(`{"data":{"rows":%s},"more":%v,"key":{"id":"sesame-0"}}`, rows, !last)
	}},
	"relay": {"Conn", commandspec.PagingSpec{Style: commandspec.PagingRelay}, func(rows string, last bool) string {
		var users []json.RawMessage
		_ = json.Unmarshal([]byte(rows), &users)
		edges := make([]string, len(users))
		for i, u := range users {
			edges[i] = `{"node":` + string(u) + `}`
		}
		return fmt.Sprintf(`{"edges":[%s],"pageInfo":{"hasNextPage":%v,"endCursor":"c1"}}`, strings.Join(edges, ","), !last)
	}},
	"offset": {"[User!]", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "first", Offset: "offset", Items: "."}, func(rows string, _ bool) string { return rows }},
}

// Blind test 9 (K57, class guard): c.Print of the bytes of an answer
// (Result.Raw, whole or in a Result of the app's) prints what c.Print of the
// Result does. Of collected pages it masked User.id, for Key.id is a
// secret. Each way of paging × Ctx.CallAll and the Ctx.Call of a replaced
// command × the run's --all, --limit and neither × the secret × each format,
// --jq and --select.
func TestRawPagesPrintAsTheirResult(t *testing.T) {
	matrix(t)
	secrets := map[string][]string{"field": {"Key.id"}, "object": {"User.key"}, "every id": {"User.id", "Key.id"}, "row": {"Key.id", "Items.items", "Data.rows", "Edge.node", "Query.find"}, "list": {"User.keys"}}
	for style, s := range rawPageStyles {
		for secret, fields := range secrets {
			t.Run(style+", "+secret, func(t *testing.T) {
				t.Parallel()
				fields := slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return f == "Query.find" && style != "offset" })
				list := genListWith(t, strings.Replace(rawPagesSDL, "ANSWER", s.answer, 1), commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.Secrets.Fields, m.Output.ListStream = fields, commandspec.Ptr(false)
					m.Output.Formats = map[string]*commandspec.Format{"self": {Kind: commandspec.FormatLines, Path: "."}}
					c := m.Field("find")
					c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
					m.Add(&commandspec.Command{Name: "all", Kind: commandspec.KindCustom, Summary: "All", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
					return m.Page(c, s.spec)
				}))
				for _, line := range []string{"all", "find", "find --all", "find --limit 3", "find --all --limit 1", "find --all --select id"} {
					if strings.Contains(line, "select") && secret == "row" {
						continue
					}
					for _, format := range []string{"-o json", "-o yaml", "-o table", "-o self", "--jq ."} {
						if format == "-o table" && (secret == "row" || secret == "object") {
							continue // a Result's columns come from its document, not from what is a mask
						}
						args := append(strings.Fields(line), strings.Fields(format)...)
						want := rawPagesRun(t, list, s.page, args, func(r *Result) any { return r })
						for name, of := range map[string]func(r *Result) any{
							"the bytes":        func(r *Result) any { return r.Raw },
							"a Result of them": func(r *Result) any { return &Result{Raw: r.Raw} },
						} {
							got := rawPagesRun(t, list, s.page, args, of)
							if got != want {
								t.Errorf("%q, %s:\n%s\nthe Result:\n%s", args, name, got, want)
							}
						}
						if secret == "field" && !strings.Contains(want, "u1") || slices.Contains(fields, "Key.id") && strings.Contains(want, "sesame") {
							t.Errorf("%q: %s", args, want)
						}
					}
				}
			})
		}
	}
}

// rawPagesRun runs a command line whose handler prints what of picks of the
// answer of find, two pages of two users; it gives the exit code and all
// that was printed.
func rawPagesRun(t *testing.T, list []byte, page func(rows string, last bool) string, args []string, of func(*Result) any) string {
	t.Helper()
	var out strings.Builder
	sent := 0
	a, err := Mount(&cobra.Command{Use: "acme"}, decodeList(t, list), Options{
		Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
			sent++
			rows := make([]string, 0, 2)
			for i := 2*sent - 1; i <= 2*sent && sent < 3; i++ {
				rows = append(rows, fmt.Sprintf(`{"id":"u%d","name":"n","key":{"id":"sesame-%d"},"keys":[{"id":"sesame-1%d"}]}`, i, i, i))
			}
			return &Response{Data: json.RawMessage(`{"find":` + page("["+strings.Join(rows, ",")+"]", sent == 2) + `}`)}, nil
		},
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	print := func(get func(string, map[string]any) (*Result, error), c *Ctx) error {
		res, err := get("find", map[string]any{"first": 2})
		if err != nil {
			return err
		}
		return c.Print(of(res))
	}
	a.Handle("all", func(c *Ctx) error { return print(c.CallAll, c) })
	a.Handle("find", func(c *Ctx) error { return print(c.Call, c) })
	return fmt.Sprintf("exit %d\n", a.Run(args)) + out.String()
}
