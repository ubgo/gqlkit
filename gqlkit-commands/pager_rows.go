package commands

import (
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// pageRows are the items of a page, and how many rows the server put on it:
// the length of the list the items come from, whatever an expression leaves
// of it ([.rows[] | select(.live)]). Where the pages end, and where the next
// one starts, is counted in rows. Of several lists it is the longest; an
// expression that reads none is counted by its items.
func pageRows(data any, path string) (items []any, rows int, err error) {
	items, rows, err = output.PageItems(data, path)
	if _, isList := data.([]any); err != nil || isList || output.PlainPath(path) {
		return items, rows, err
	}
	plain := output.Plain(data)
	for i, name := range jqshape.Lists(path, dataShape("", plain)) {
		if i == 0 {
			rows = 0
		}
		rows = max(rows, len(listAt(plain, name)))
	}
	return items, rows, nil
}

// listAt is the list at a path of field names (".data.rows").
func listAt(v any, path string) []any {
	for _, f := range strings.Split(strings.TrimPrefix(path, "."), ".") {
		obj, _ := v.(map[string]any)
		v = obj[f]
	}
	list, _ := v.([]any)
	return list
}

// dataShape is what jqshape reads of a value in hand: its objects and lists
// by name, a list's items as its first one.
func dataShape(name string, v any) *jqshape.Value {
	switch t := v.(type) {
	case []any:
		elem := jqshape.Any
		if len(t) > 0 {
			elem = dataShape(name+"[]", t[0])
		}
		return &jqshape.Value{Kind: jqshape.List, Name: name, Elem: elem}
	case map[string]any:
		return &jqshape.Value{Kind: jqshape.Object, Name: name,
			Field: func(f string) *jqshape.Value {
				if x, there := t[f]; there {
					return dataShape(name+"."+f, x)
				}
				return jqshape.Any
			},
			Fields: func() []string { return slices.Sorted(maps.Keys(t)) },
		}
	}
	return jqshape.Any
}
