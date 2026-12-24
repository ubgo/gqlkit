package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestANullListIsAnEmptyPage (blind test 8): Items "[.rows[] |
// select(.live)]" over a page with rows null was exit 1, "cannot iterate
// over: null". Every shape of Items that iterates ends as the plain path
// does, in what it prints, its exit and its error's code: each style ×
// rows, or the object that holds them, null or left out × on the first, a
// later, the last page × how the items are read and printed.
func TestANullListIsAnEmptyPage(t *testing.T) {
	matrix(t)
	styles := map[string]commandspec.PagingSpec{
		"offset":        {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"},
		"short page":    {Style: commandspec.PagingPage, Limit: "limit", Page: "page"},
		"page, hasNext": {Style: commandspec.PagingPage, Limit: "limit", Page: "page", HasNext: ".more"},
		"page, total":   {Style: commandspec.PagingPage, Limit: "limit", Page: "page", TotalPages: ".pages"},
		"cursor":        {Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: ".next"},
		"relay":         {Style: commandspec.PagingRelay, Limit: "limit", Cursor: "after", Next: ".next", HasNext: ".more"},
	}
	shapes := []string{"[ROWS[]]", "[ROWS[:9][]]", "[ROWS[] | select(.live)]", "ROWS | map(select(.live))", "ROWS | sort_by(.n)", "[ROWS[] | {id, live, n}]", ". as $p | [ROWS[] | select($p.note == null)]"}
	runs := []string{"-o table", "-o ids", "-o tmpl", "--all", "--all -o yaml", "--all --jq length", "--limit 3", "--limit 3 -o table"}
	const sdl = `type Row { id: ID! live: Boolean! n: Int! } type Data { rows: [Row!] }
type Page { rows: [Row!] data: Data note: String next: String more: Boolean! pages: Int! }
type Query { list(limit: Int, offset: Int, page: Int, after: String): Page! }`
	for name, spec := range styles {
		for _, rows := range []string{".rows", ".data.rows"} {
			t.Run(name+rows, func(t *testing.T) {
				t.Parallel()
				spec := spec // the two row paths of a style run at once
				listOf := func(items string) []byte {
					return genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
						m.App.Name, m.Paging.PageSize = "acme", 2
						m.Output.Formats = map[string]*commandspec.Format{"ids": {Kind: commandspec.FormatLines, Path: ".id"}, "tmpl": {Kind: commandspec.FormatTemplate, Text: "{{len .}}{{range .}} {{.id}}{{end}}\n"}}
						m.Field("list").Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "n")}
						spec.Items = items
						return do(m.Rename("list", "list"), m.Page(m.Field("list"), spec))
					}))
				}
				plain := listOf(rows)
				for _, shape := range shapes {
					items := strings.ReplaceAll(shape, "ROWS", rows)
					list := listOf(items)
					for _, at := range []int{1, 2, 3} {
						for _, what := range []string{"rows", "data"} {
							if what == "data" && rows == ".rows" {
								continue
							}
							for _, run := range runs {
								var got [2]string
								for i, l := range [][]byte{plain, list} {
									e := newEnv(t, l)
									e.fake.handlers["list"] = pagesWithout(spec.Style, what, at)
									r := e.run("", append([]string{"list"}, strings.Fields(run)...)...)
									var line Error
									_ = json.Unmarshal([]byte(r.stderr), &line)
									got[i] = fmt.Sprintf("exit %d %s %q", r.code, line.Code, r.stdout)
								}
								if got[0] != got[1] {
									t.Errorf("%s, %s null on page %d, %s:\n%s, the plain path: %s", items, what, at, run, got[1], got[0])
								}
							}
						}
					}
				}
			})
		}
	}
}

// pagesWithout answers three pages of two rows, with the rows, or the object
// that holds them, null on page at.
func pagesWithout(style, what string, at int) func(gqlReq) (int, string, map[string]string) {
	return func(r gqlReq) (int, string, map[string]string) {
		no := 1
		switch style {
		case commandspec.PagingOffset:
			from, _ := r.Variables["offset"].(float64)
			no = int(from)/2 + 1
		case commandspec.PagingPage:
			if n, given := r.Variables["page"].(float64); given {
				no = int(n)
			}
		default:
			_, _ = fmt.Sscan(fmt.Sprint(r.Variables["after"]), &no)
		}
		rows := []any{}
		for i := no*2 - 1; i <= no*2 && no <= 3; i++ {
			rows = append(rows, map[string]any{"id": fmt.Sprint(i), "live": true, "n": i})
		}
		page := map[string]any{"rows": rows, "data": map[string]any{"rows": rows}, "note": nil, "next": nil, "more": no < 3, "pages": 3}
		if no < 3 {
			page["next"] = fmt.Sprint(no + 1)
		}
		if no == at {
			if page["rows"] = nil; what == "rows" {
				page["data"] = map[string]any{"rows": nil}
			} else {
				page["data"] = nil
			}
		}
		b, _ := json.Marshal(map[string]any{"data": map[string]any{"list": page}})
		return 200, string(b), nil
	}
}

// The same for Output.From, whose jq picks the rows of a format.
func TestANullListHasNoRows(t *testing.T) {
	t.Parallel()
	const sdl = `type Row { id: ID! live: Boolean! } type Page { rows: [Row!] note: String } type Query { page: Page all: [Row!] }`
	for field, froms := range map[string][2]string{"page": {".rows", "[.rows[] | select(.live)]"}, "all": {".", "map(select(.live))"}} {
		for _, format := range []string{"table", "ids", "tmpl"} {
			for _, answer := range []string{`{"rows":null,"note":null}`, `{"rows":[],"note":null}`} {
				if field == "all" {
					answer = map[bool]string{true: "null", false: "[]"}[strings.Contains(answer, "null,")]
				}
				var got [2]string
				for i, from := range froms {
					e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						m.Output.Formats = map[string]*commandspec.Format{"ids": {Kind: commandspec.FormatLines, Path: ".id"}, "tmpl": {Kind: commandspec.FormatTemplate, Text: "{{len .}}\n"}}
						m.Field(field).Output = &commandspec.CommandOutput{From: from, Columns: commandspec.Columns("id")}
						return m.Rename(field, field)
					})))
					e.fake.on(field, answer)
					r := e.run("", field, "-o", format)
					got[i] = fmt.Sprintf("exit %d %q %s", r.code, r.stdout, r.stderr)
				}
				if got[0] != got[1] {
					t.Errorf("%s -o %s of %s: From %s gives %s; From %s gives %s", field, format, answer, froms[1], got[1], froms[0], got[0])
				}
			}
		}
	}
}
