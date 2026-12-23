package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAPagedRunLacksNothingItFills (blind test 8, J24, J58): every style ×
// page size needed, optional or not there × position needed or optional ×
// top level, in an optional and in a needed input object × that object's
// JSON kept or not × a start given or not × --all, --limit, both and CallAll
// × run and dry run. What the run fills itself is never missing: it reads
// the rows from the start on, and sends the size wherever the API needs one.
func TestAPagedRunLacksNothingItFills(t *testing.T) {
	matrix(t)
	t.Parallel()
	styles := []struct {
		name, pos, typ, flag, start string
		answer                      string
		spec                        commandspec.PagingSpec
	}{
		{"offset", "offset", "Int", "--offset", "2", "[Row!]!", commandspec.PagingSpec{Style: commandspec.PagingOffset, Items: "."}},
		{"page", "page", "Int", "--page", "2", "[Row!]!", commandspec.PagingSpec{Style: commandspec.PagingPage, Items: "."}},
		{"cursor", "after", "ID", "--after", "2", "Cur!", commandspec.PagingSpec{Style: commandspec.PagingCursor, Next: ".next", Items: ".items"}},
	}
	for _, st := range styles {
		for _, size := range []string{"Int!", "Int", ""} {
			for _, need := range []string{"", "!"} {
				for _, place := range []string{"top", "In", "In!"} {
					if size == "" && st.name != "cursor" || need != "" && st.name == "cursor" {
						continue // no end to count, no first page
					}
					for _, whole := range []bool{true, false} {
						if place == "top" && !whole {
							continue
						}
						t.Run(fmt.Sprintf("%s, size %q, position%s, %s, whole %v", st.name, size, need, place, whole), func(t *testing.T) {
							t.Parallel()
							args, prefix := st.pos+": "+st.typ+need, ""
							if size != "" {
								args += " size: " + size
							}
							sdl := "type Row { id: ID! }\ntype Cur { items: [Row!]! next: ID }\n"
							if place == "top" {
								sdl += "type Query { rows(" + args + "): " + st.answer + " }"
							} else {
								prefix = "pg."
								sdl += "input In { " + args + " }\ntype Query { rows(pg: " + place + "): " + st.answer + " }"
							}
							spec := st.spec
							switch st.name {
							case "offset":
								spec.Offset = prefix + st.pos
							case "page":
								spec.Page = prefix + st.pos
							default:
								spec.Cursor = prefix + st.pos
							}
							if size != "" {
								spec.Limit = prefix + "size"
							}
							one := 1
							list := genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &one}}, hook(func(m *commandgen.Model) error {
								m.App.Name, m.Paging.PageSize = "acme", 2
								m.Add(&commandspec.Command{Name: "app count", Kind: commandspec.KindCustom, Summary: "Count", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
								if err := do(m.Rename("rows", "rows"), m.Page(m.Field("rows"), spec)); err != nil || whole {
									return err
								}
								c := m.Field("rows")
								c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Name == "pg" })
								return nil
							}))
							for _, flags := range [][]string{{"--all"}, {"--limit", "3"}, {"--all", "--limit", "3"}, {"--all", "--size", "3"}, nil} {
								if size == "" && slices.Contains(flags, "--size") {
									continue
								}
								for _, given := range []bool{false, true} {
									for _, dry := range []bool{false, true} {
										checkPagedFills(t, list, st.name, prefix+st.pos, st.flag, st.start, size == "Int!", flags, given, dry)
									}
								}
							}
						})
					}
				}
			}
		}
	}
}

// checkPagedFills runs rows, or CallAll of it where flags is nil, against
// seven rows.
func checkPagedFills(t *testing.T, list []byte, style, pos, flag, start string, sized bool, flags []string, given, dry bool) {
	t.Helper()
	e := newEnv(t, list)
	e.fake.handlers["rows"] = func(r gqlReq) (int, string, map[string]string) {
		in := r.Variables
		if obj, ok := in["pg"].(map[string]any); ok {
			in = obj
		}
		size, first := 2, 0
		if n, ok := in["size"].(float64); ok {
			size = int(n)
		} else if sized {
			t.Errorf("%s %v, start given %v: sent without the size the API needs: %s", style, flags, given, sentJSON(r.Variables))
		}
		switch style {
		case "offset":
			n, _ := in["offset"].(float64)
			first = int(n)
		case "page":
			n, ok := in["page"].(float64)
			if !ok {
				n = 1
			}
			first = (int(n) - 1) * size
		default:
			_, _ = fmt.Sscan(fmt.Sprint(in["after"]), &first)
		}
		var rows []string
		for i := first; i < min(first+size, 7); i++ {
			rows = append(rows, fmt.Sprintf(`{"id":"x%d"}`, i))
		}
		body := "[" + strings.Join(rows, ",") + "]"
		if style == "cursor" {
			next := "null"
			if first+size < 7 {
				next = fmt.Sprintf(`"%d"`, first+size)
			}
			body = `{"items":` + body + `,"next":` + next + `}`
		}
		return 200, `{"data":{"rows":` + body + `}}`, nil
	}
	args := append([]string{"rows"}, flags...)
	from, to := 0, 7
	vars := map[string]any{}
	switch {
	case flags == nil:
		if args = []string{"app", "count"}; given {
			vars[pos] = json.Number(start)
			if style == "cursor" {
				vars[pos] = start
			}
		}
	case given:
		args = append(args, flag, start)
	}
	e.setup = func(a *App) {
		a.Handle("app count", func(c *Ctx) error {
			res, err := c.CallAll("rows", vars)
			if err == nil && res != nil {
				err = c.Print(res)
			}
			return err
		})
	}
	if given {
		from = 2
		if style == "page" && slices.Contains(flags, "--size") {
			from = 3 // the second page of three
		}
	}
	if slices.Contains(flags, "--limit") {
		to = from + 3
	}
	if dry {
		args = append(args, "--dry-run")
	}
	r := e.run("", args...)
	at := fmt.Sprintf("%s %v, start given %v, dry run %v", style, args, given, dry)
	if r.code != 0 {
		t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
		return
	}
	if dry {
		if sized && !strings.Contains(r.stdout, `"size":`) {
			t.Errorf("%s: no size: %s", at, r.stdout)
		}
		return
	}
	var want []string
	for i := from; i < to; i++ {
		want = append(want, fmt.Sprintf(`"x%d"`, i))
	}
	if ids := itemIDs(r.stdout); !slices.Equal(ids, want) {
		t.Errorf("%s: %v, want %v", at, ids, want)
	}
}

// TestAPageSizeIsAskedForByItsFlag (blind test 8, J24): one page from a
// start on needs the size the API has no default for, and the error names
// the runner's --limit, which fills it, not the object's JSON alone.
func TestAPageSizeIsAskedForByItsFlag(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Query { cur(pg: CI): P! }
input CI { limit: Int! after: String }
type P { items: [String!]! next: String }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return do(m.Rename("cur", "cur"), m.Page(m.Field("cur"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "pg.limit", Cursor: "pg.after", Next: ".next", Items: ".items"}))
	}))
	e := newEnv(t, list)
	r := e.run("", "cur", "--after", "3")
	if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "needs pg.limit: give it in --limit or --pg-json") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}
