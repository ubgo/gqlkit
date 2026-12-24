package output

import (
	"strings"
	"testing"
)

// Every cell parsed and compiled its column's jq again: some 80 objects for
// each. The budget is of objects and not of time, so a busy machine changes
// nothing; the test is not parallel, so what it counts is its own.
func TestACellsBudget(t *testing.T) { //nolint:paralleltest // it counts the memory of the process
	const few, many, most = 100, 1100, 40
	f := table(Column{Title: "NAME", Path: ".owner.name"}, Column{Title: "TAGS", Path: `.tags | map(ascii_upcase) | join(",")`}, Column{Title: "SUM", Path: "[.a, .b] | add"})
	objects := func(rows int) float64 {
		answer := "[" + strings.TrimSuffix(strings.Repeat(`{"owner":{"name":"Bo"},"tags":["a"],"a":1,"b":2},`, rows), ",") + "]"
		v, err := Decode([]byte(answer))
		if err != nil {
			t.Fatal(err)
		}
		return testing.AllocsPerRun(3, func() {
			var b strings.Builder
			if err := f.Write(&b, v, Options{Context: t.Context(), Now: now}); err != nil || !strings.Contains(b.String(), "Bo    A     3") {
				t.Fatal(err, b.String()[:60])
			}
		})
	}
	a, b := objects(few), objects(many)
	each := (b - a) / float64((many-few)*len(f.Columns))
	t.Logf("%.1f objects for a cell", each)
	if each > most {
		t.Errorf("a cell takes %.0f objects, over the budget of %d", each, most)
	}
}
