package commandspec

import "testing"

func cellA(map[string]any) string { return "a" }
func cellB(map[string]any) string { return "b" }

// Lists that differ only in which Go function a column uses are different;
// the same function is the same; other fields compare as reflect.DeepEqual
// does.
func TestEqual(t *testing.T) {
	t.Parallel()
	mk := func(f ColumnFunc, title string) *List {
		return &List{Commands: []*Command{{Name: "x", Output: &CommandOutput{Columns: []Column{ColumnFromFunc(title, f)}}}}}
	}
	for _, tc := range []struct {
		name string
		b    *List
		want bool
	}{
		{"same function", mk(cellA, "T"), true},
		{"other function", mk(cellB, "T"), false},
		{"other title", mk(cellA, "U"), false},
		{"nil function", mk(nil, "T"), false},
		{"nil list", nil, false},
	} {
		if got := Equal(mk(cellA, "T"), tc.b); got != tc.want {
			t.Errorf("%s: Equal = %v, want %v", tc.name, got, tc.want)
		}
	}
}
