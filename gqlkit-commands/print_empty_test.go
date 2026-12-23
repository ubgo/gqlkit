package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAnEmptyPageIsAListEverywhere (class guard, I55 of blind test 7):
// every paging style × the page as sent, --all and --limit × an empty list
// and a null one × a Go format, a template that counts, --jq over the
// format, lines, key-value and a table: what reads the items gets a list
// with none, never null.
func TestAnEmptyPageIsAListEverywhere(t *testing.T) {
	t.Parallel()
	for _, op := range pagedOps {
		list := genListWith(t, pagingSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name, m.Paging.PageSize = "acme", matrixPageSize
			m.Output.Formats = map[string]*commandspec.Format{
				"gofmt": {Kind: commandspec.FormatGo},
				"count": {Kind: commandspec.FormatTemplate, Text: "{{len .}}\n"},
				"ids":   {Kind: commandspec.FormatLines, Path: ".id"},
				"kv":    {Kind: commandspec.FormatKeyValue, Key: "id", Value: "id", Style: commandspec.KVJSON},
			}
			return m.Edit(op.field, func(c *commandspec.Command) error { return m.Page(c, op.spec) })
		}))
		for _, null := range []bool{false, true} {
			for _, more := range [][]string{nil, {"--all"}, {"--limit", "2"}} {
				for format, want := range map[string]string{"gofmt": "[]\n", "count": "0\n", "ids": "", "kv": "{}\n", "table": "ID  NAME\n"} {
					if format == "table" && op.field == "edges" {
						want = "" // its rows have no plain field, so no columns
					}
					s := &modelServer{schema: modelSchema(t, pagingSDL)}
					s.fail = func(_ int, _ Request, resp *Response) (*Response, error) {
						if null {
							// A server that writes its empty list as null.
							resp.Data = json.RawMessage(strings.NewReplacer(`"items":[]`, `"items":null`, `"edges":[]`, `"edges":null`).Replace(string(resp.Data)))
						}
						return resp, nil
					}
					r := runModelApp(t, decodeList(t, list), s, func(a *App) {
						a.Format("gofmt", func(w io.Writer, data any) error { return json.NewEncoder(w).Encode(data) })
					}, nil, append(append([]string{op.field}, more...), "-o", format)...)
					if r.code != 0 || r.stdout != want {
						t.Errorf("%s %q -o %s, null %v: exit %d %q %s, want %q", op.field, more, format, null, r.code, r.stdout, r.stderr, want)
					}
				}
			}
		}
	}
}

type (
	emptyRow struct {
		ID   string   `json:"id"`
		Tags []string `json:"tags"`
	}
	emptyBase struct {
		Notes []string `json:"notes"`
	}
	emptyReport struct {
		emptyBase
		Rows    []emptyRow          `json:"rows"`
		By      map[string][]int    `json:"by"`
		None    map[string]int      `json:"none"`
		Next    *emptyReport        `json:"next,omitempty"`
		Left    []string            `json:"left,omitempty"`
		Zero    []string            `json:"zero,omitzero"`
		Any     any                 `json:"any"`
		Raw     json.RawMessage     `json:"raw"`
		At      time.Time           `json:"at"`
		Bytes   []byte              `json:"bytes"`
		Pair    [2][]string         `json:"pair"`
		Hidden  []string            `json:"-"`
		private []string            //nolint:unused // an unexported field is left alone
		Ptr     *[]string           `json:"ptr"`
		Own     ownJSON             `json:"own"`
		Deep    []map[string][]bool `json:"deep"`
	}
	ownJSON []string
)

// MarshalJSON writes a list its own way.
func (o ownJSON) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf(`"own %d"`, len(o))), nil }

// TestAHandlersEmptyListIsAList (class guard, I40 of blind test 7): a nil
// slice a handler prints is [], as an empty one is: every kind of list ×
// where it stands (the value, a map, a struct's field, an embedded one, a
// list's item, behind a pointer) × every format that shows it; what is no
// list, or writes its own JSON, prints as before, and the handler's value
// is not changed.
func TestAHandlersEmptyListIsAList(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Query { ok: Int }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = map[string]*commandspec.Format{"gofmt": {Kind: commandspec.FormatGo}, "count": {Kind: commandspec.FormatTemplate, Text: "{{len .}}\n"}}
		m.Add(&commandspec.Command{Name: "report", Kind: commandspec.KindCustom, Summary: "Print rows", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
	run := func(v any, args ...string) result {
		return runModelApp(t, decodeList(t, list), &modelServer{schema: modelSchema(t, `type Query { ok: Int }`)}, func(a *App) {
			a.Handle("report", func(c *Ctx) error { return c.Print(v) })
			a.Format("gofmt", func(w io.Writer, data any) error { return json.NewEncoder(w).Encode(data) })
		}, nil, append([]string{"report"}, args...)...)
	}
	for _, v := range []any{[]string(nil), []string{}, []emptyRow(nil), []*emptyRow(nil), []any(nil), []map[string]any(nil), [][]int(nil), []json.RawMessage(nil), slices.Clip([]int(nil)), (func() *[]string { var l []string; return &l })()} {
		for format, want := range map[string]string{"json": "[]\n", "yaml": "[]\n", "table": "", "gofmt": "[]\n", "count": "0\n"} {
			if r := run(v, "-o", format); r.code != 0 || r.stdout != want {
				t.Errorf("%T -o %s: exit %d %q %s, want %q", v, format, r.code, r.stdout, r.stderr, want)
			}
		}
		if r := run(v, "--jq", ".[] | .id"); r.code != 0 || r.stdout != "" {
			t.Errorf("%T --jq '.[] | .id': exit %d %q %s", v, r.code, r.stdout, r.stderr)
		}
	}
	report := emptyReport{Next: &emptyReport{Any: []string(nil)}, Any: map[string]any{"l": []int(nil), "n": nil}, By: map[string][]int{"a": nil, "b": {1}}, Rows: []emptyRow{{ID: "1"}}, Deep: []map[string][]bool{{"x": nil}, nil}, Ptr: new([]string)}
	const inner = `{"notes":[],"rows":[],"by":null,"none":null,"any":[],"raw":null,"at":"0001-01-01T00:00:00Z","bytes":null,"pair":[[],[]],"ptr":null,"own":"own 0","deep":[]}`
	want := `{"notes":[],"rows":[{"id":"1","tags":[]}],"by":{"a":[],"b":[1]},"none":null,"next":` + inner + `,"any":{"l":[],"n":null},"raw":null,"at":"0001-01-01T00:00:00Z","bytes":null,"pair":[[],[]],"ptr":[],"own":"own 0","deep":[{"x":[]},null]}` + "\n"
	for _, v := range []any{report, &report} {
		if r := run(v); r.code != 0 || r.stdout != want {
			t.Errorf("%T: exit %d %s\n got %s\nwant %s", v, r.code, r.stderr, r.stdout, want)
		}
	}
	if report.Rows[0].Tags != nil || report.Next.Rows != nil || report.By["a"] != nil || *report.Ptr != nil || report.private != nil {
		t.Error("the handler's own value was changed")
	}
	for v, want := range map[any]string{nil: "null\n", (*emptyRow)(nil): "null\n", 3: "3\n", "x": "\"x\"\n"} {
		if r := run(v); r.code != 0 || r.stdout != want {
			t.Errorf("%T: exit %d %q %s, want %q", v, r.code, r.stdout, r.stderr, want)
		}
	}
	type loop struct{ Next *loop }
	round := &loop{}
	round.Next = round
	if r := run(round); r.code != commandspec.ExitOutputFailed {
		t.Errorf("a value that holds itself: exit %d %s", r.code, r.stderr)
	}
}
