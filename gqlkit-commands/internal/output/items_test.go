package output

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func TestItems(t *testing.T) {
	t.Parallel()
	const page = `{"rows":[{"z":1,"a":2}],"one":{"z":1},"none":null,"in":{"rows":[3]},"edges":[{"node":{"z":1,"a":2}},{"node":null},null],"$x":[4]}`
	for _, tc := range []struct{ data, path, want string }{
		{page, ".rows", `[{"z":1,"a":2}]`},
		{page, ".in.rows", `[3]`},
		{page, ".one", `[{"z":1}]`},
		{page, ".none", `null`},
		{page, ".missing.rows", `null`},
		{page, "[.edges[].node]", `[{"z":1,"a":2}]`},
		{page, "[.in.rows[].x]", `null`},
		{page, ".rows[]", `[{"a":2,"z":1}]`}, // jq: the key order is lost
		{page, `."$x"`, `[4]`},
		{`[1,2]`, "", `[1,2]`},
		{`[1,2]`, ".", `[1,2]`},
		{`[{"z":1,"a":2}]`, ".rows", `[{"z":1,"a":2}]`}, // the rows already
		{`null`, ".", `null`},
		{`5`, "", `[5]`},
	} {
		got, err := Items(decode(t, tc.data), tc.path)
		b, _ := marshal(got)
		if err != nil || string(b) != tc.want {
			t.Errorf("Items(%s) = %s, %v; want %s", tc.path, b, err, tc.want)
		}
	}
	if _, err := Items(decode(t, page), ".["); err == nil {
		t.Error("a broken path passed")
	}
}

func bigTable(tb testing.TB) (any, Options) {
	tb.Helper()
	rows := make([]string, 1000)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":%d,"title":"Row %d","owner":{"name":"alice"},"done":true}`, i, i)
	}
	data, err := Decode([]byte("[" + strings.Join(rows, ",") + "]"))
	if err != nil {
		tb.Fatal(err)
	}
	return data, Options{Format: commandspec.Format{Kind: commandspec.FormatTable}, Columns: []commandspec.Column{
		commandspec.ColumnFromPath("id"), commandspec.ColumnFromPath("title"), {Title: "OWNER", Path: ".owner.name"}, commandspec.ColumnFromPath("done"),
	}}
}

// TestTableBudget: every cell used to parse and compile its column's path
// again, 34 allocations a cell and 10 ms for this table. It is not parallel: AllocsPerRun
// counts the whole process.
func TestTableBudget(t *testing.T) {
	data, o := bigTable(t)
	var buf bytes.Buffer
	const cells, budget = 4 * 1000, 20
	got := testing.AllocsPerRun(3, func() {
		buf.Reset()
		if err := Write(&buf, data, o); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("%.1f allocations a cell", got/cells)
	if got > cells*budget {
		t.Errorf("%.0f allocations for %d cells, %.0f each; the budget is %d", got, cells, got/cells, budget)
	}
}

func BenchmarkTable(b *testing.B) {
	data, o := bigTable(b)
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		if err := Write(&buf, data, o); err != nil {
			b.Fatal(err)
		}
	}
}
