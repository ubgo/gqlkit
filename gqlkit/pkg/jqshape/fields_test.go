package jqshape

import (
	"slices"
	"testing"
)

// TestFieldsAreAllTheFieldsRead: the generator keeps the fields the paging
// reads in a --select, so one read inside any part of an expression counts:
// a branch, an alternative, each item, an assignment.
func TestFieldsAreAllTheFieldsRead(t *testing.T) {
	leaf := func(name string) *Value { return &Value{Kind: Bool, Name: name} }
	row := &Value{Kind: Object, Name: ".rows[]", Field: func(n string) *Value {
		if n == "live" {
			return leaf(".rows[].live")
		}
		return nil
	}, Lacks: func(n string) string { return "no " + n }, Fields: func() []string { return []string{"live"} }}
	page := &Value{Kind: Object, Name: ".", Field: func(n string) *Value {
		switch n {
		case "rows":
			return &Value{Kind: List, Name: ".rows", Elem: row}
		case "by":
			return &Value{Kind: Object, Name: ".by", Field: func(string) *Value { return row }, Fields: func() []string { return []string{"a"} }}
		case "more":
			return leaf(".more")
		}
		return nil
	}, Lacks: func(n string) string { return "no " + n }, Fields: func() []string { return []string{"rows", "more"} }}
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"", nil},
		{".more", []string{".more"}},
		{"[.rows[] | select(.live)]", []string{".rows", ".rows[].live"}},
		{".rows | map(select(.live))", []string{".rows", ".rows[].live"}},
		{".gone // .more", []string{".more"}},
		{"if .more then .rows else [] end", []string{".more", ".rows"}},
		{"try .more catch false", []string{".more"}},
		{".rows |= map(.live)", []string{".rows"}},
		// .[] takes whatever fields there are, so it needs none by name.
		{"[.rows[] | .[]]", []string{".rows"}},
		{".by[] | .live", []string{".by", ".rows[].live"}},
		{"def f: .more; f", []string{".more"}},
	} {
		got := slices.Compact(slices.Sorted(slices.Values(Fields(tc.text, page))))
		want := slices.Sorted(slices.Values(tc.want))
		if !slices.Equal(got, want) {
			t.Errorf("%s reads %q, want %q", tc.text, got, want)
		}
	}
}
