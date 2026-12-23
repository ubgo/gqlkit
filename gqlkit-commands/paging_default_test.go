package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// startStyles are the paged fields of TestPagingStartsAtTheDefault: the
// arguments (%s: the schema's default of the position), the position's name
// and flag, its default, which is the third row, and one a person gives,
// which is the fifth.
var startStyles = []struct {
	name, args, at, flag string
	def, given           any
	spec                 commandspec.PagingSpec
}{
	{"offset", "limit: Int, offset: Int%s", "offset", "--offset", float64(2), float64(4), commandspec.PagingSpec{Style: commandspec.PagingOffset}},
	{"offset in an object", "in: At", "in.offset", "--offset", float64(2), float64(4), commandspec.PagingSpec{Style: commandspec.PagingOffset}},
	{"offset in a default object", "in: At = {offset: 2, sort: \"up\"}", "in.offset", "--offset", float64(2), float64(4), commandspec.PagingSpec{Style: commandspec.PagingOffset}},
	{"page", "page: Int%s, size: Int", "page", "--page", float64(2), float64(3), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "size", Items: "."}},
	{"page from 0", "page: Int%s, size: Int", "page", "--page", float64(1), float64(2), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "size", Items: ".", Start: commandspec.Ptr(0)}},
	{"cursor", "limit: Int, cursor: String%s", "cursor", "--cursor", "c2", "c4", commandspec.PagingSpec{Style: commandspec.PagingCursor}},
	{"relay", "first: Int, after: String%s", "after", "--after", "c2", "c4", commandspec.PagingSpec{Style: commandspec.PagingRelay}},
}

// TestPagingStartsAtTheDefault (blind test 8, J2): every paging style × the
// position's default from a hook, the schema or nowhere × plain, --limit,
// --all, both, --limit 1 × the position given or not × run and dry run: a
// paged run starts where the plain one does and where help says. Offset and
// numbered pages began at the first item.
func TestPagingStartsAtTheDefault(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, st := range startStyles {
		for _, from := range []string{"nowhere", "hook", "schema"} {
			if strings.Contains(st.name, "default object") && from != "schema" {
				continue
			}
			t.Run(st.name+"/"+from, func(t *testing.T) {
				t.Parallel()
				answer, item := "[Row!]!", "."
				switch st.spec.Style {
				case commandspec.PagingCursor:
					answer, item = "Cur!", "items"
				case commandspec.PagingRelay:
					answer, item = "Conn!", "nodes"
				}
				def := ""
				if from == "schema" {
					b, _ := json.Marshal(st.def)
					def = " = " + string(b)
				}
				sdl := "type Row { id: ID! }\ntype Cur { items: [Row!]! nextCursor: String }\ntype Conn { nodes: [Row!]! pageInfo: PageInfo! }\ntype PageInfo { hasNextPage: Boolean! endCursor: String }\n" +
					"input At { limit: Int offset: Int" + def + " sort: String }\ntype Query { rows(" + strings.ReplaceAll(st.args, "%s", def) + "): " + answer + " }"
				one := 1
				list := genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &one}}, hook(func(m *commandgen.Model) error {
					m.App.Name, m.Paging.PageSize = "acme", 2
					if from == "hook" {
						m.Field("rows").Arg(st.at).Default = st.def
					}
					return m.Page(m.Field("rows"), st.spec)
				}))
				for _, flags := range [][]string{nil, {"--limit", "3"}, {"--all"}, {"--all", "--limit", "3"}, {"--limit", "1"}} {
					for _, given := range []bool{false, true} {
						for _, dry := range []bool{false, true} {
							args := append([]string{"rows"}, flags...)
							want, at := 1, any(nil)
							if from != "nowhere" {
								want, at = 3, st.def
							}
							if given {
								want, at = 5, st.given
								args = append(args, st.flag, fmt.Sprint(st.given))
							}
							checkPagingStart(t, st.at, list, args, item, want, at, dry)
						}
					}
				}
			})
		}
	}
}

// checkPagingStart runs args against a server of nine rows whose pages hold
// two unless asked otherwise, and checks the first row printed; a dry run
// shows the position at (nil: none, or the first page's).
func checkPagingStart(t *testing.T, name string, list []byte, args []string, item string, want int, at any, dry bool) {
	t.Helper()
	e := newEnv(t, list)
	decoded := decodeList(t, list)
	c := decoded.Commands[0]
	start := 1
	if c.Paging.Start != nil {
		start = *c.Paging.Start
	}
	pos := func(vars map[string]any) any {
		var v any = vars
		for _, p := range strings.Split(name, ".") {
			obj, _ := v.(map[string]any)
			v = obj[p]
		}
		return v
	}
	// The schema's defaults, as a server puts them in.
	served := func(vars map[string]any, name string) any {
		if v := pos(vars); v != nil {
			return v
		}
		a := c.Arg(name)
		if whole := c.Whole("in"); whole != nil && vars["in"] == nil {
			if whole.Default == nil {
				return a.Default // what help says; the object is not sent
			}
			return pos(map[string]any{"in": whole.Default})
		}
		return a.Default
	}
	e.fake.handlers["rows"] = func(r gqlReq) (int, string, map[string]string) {
		size := 2
		in, _ := r.Variables["in"].(map[string]any)
		for _, vars := range []map[string]any{r.Variables, in} {
			for _, k := range []string{"limit", "size", "first"} {
				if n, ok := vars[k].(float64); ok {
					size = int(n)
				}
			}
		}
		if in != nil && c.Whole("in").Default != nil && in["sort"] != "up" && len(args) > 1 && !strings.HasPrefix(args[len(args)-2], "--offset") {
			t.Errorf("%v: the rest of the object's default is gone: %v", args, in)
		}
		first := 0
		switch v := served(r.Variables, name).(type) {
		case string:
			_, _ = fmt.Sscanf(v, "c%d", &first)
		case nil:
		default:
			n, _ := toInt(v)
			first = n
			if c.Paging.Style == commandspec.PagingPage {
				first = (n - start) * size
			}
		}
		rows := []string{}
		for i := first; i < min(first+size, 9); i++ {
			rows = append(rows, fmt.Sprintf(`{"id":"x%d"}`, i+1))
		}
		body := "[" + strings.Join(rows, ",") + "]"
		next := "null"
		if first+size < 9 {
			next = fmt.Sprintf(`"c%d"`, first+size)
		}
		switch item {
		case "items":
			body = `{"items":` + body + `,"nextCursor":` + next + `}`
		case "nodes":
			body = fmt.Sprintf(`{"nodes":%s,"pageInfo":{"hasNextPage":%v,"endCursor":%s}}`, body, next != "null", next)
		}
		return 200, `{"data":{"rows":` + body + `}}`, nil
	}
	if dry {
		r := e.run("", append(args, "--dry-run")...)
		var out struct{ Variables map[string]any }
		if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
			t.Fatalf("%v: %v %s", args, err, r.stderr)
		}
		got := served(out.Variables, name)
		if at == nil && (got == float64(0) || got == float64(start)) {
			got = nil
		}
		if fmt.Sprint(got) != fmt.Sprint(at) {
			t.Errorf("%v, dry run: starts at %v, want %v: %s", args, got, at, r.stdout)
		}
		return
	}
	r := e.run("", args...)
	ids := itemIDs(r.stdout)
	if r.code != 0 || len(ids) == 0 || ids[0] != fmt.Sprintf(`"x%d"`, want) {
		t.Errorf("%v: exit %d, starts with %v, want x%d: %s", args, r.code, ids, want, r.stderr)
	}
}
