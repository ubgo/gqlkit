package output

import (
	"errors"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
)

// Item paths read without jq, which would lose the key order: plain field
// names (".values", ".a.b"), and one field of each element of a list
// ("[.edges[].node]").
var (
	fieldPath   = regexp.MustCompile(`^(\.[A-Za-z_][A-Za-z0-9_]*)+$`)
	elementPath = regexp.MustCompile(`^\[((?:\.[A-Za-z_][A-Za-z0-9_]*)+)\[\]((?:\.[A-Za-z_][A-Za-z0-9_]*)+)\]$`)
)

// Items is the list at a path of an answer: the rows of a table, the pairs
// of a key-value format, the items of a page. "" and "." are the answer
// itself. One value that is not a list is a list of one, null is empty.
// A path that starts with a field name leads from the whole answer, so data
// that is a list already (the items --all collected, a --jq result) is the
// list. The items keep their key order, except those of a path that needs
// jq.
func Items(data any, path string) ([]any, error) {
	list, isList := data.([]any)
	m := elementPath.FindStringSubmatch(path)
	switch {
	case path == "" || path == ".":
		return asList(data), nil
	case isList && (m != nil || fieldPath.MatchString(path)):
		return list, nil
	case fieldPath.MatchString(path):
		return asList(at(data, path)), nil
	case m != nil:
		var out []any
		for _, x := range asList(at(data, m[1])) {
			if v := at(x, m[2]); v != nil {
				out = append(out, v)
			}
		}
		return out, nil
	}
	res, err := jqx.Run(path, Exact(data), nil)
	if err != nil {
		return nil, err
	}
	if len(res) == 1 {
		return asList(res[0]), nil
	}
	return res, nil
}

// ErrNotList is a page whose items are not a list.
var ErrNotList = errors.New("the items are not a list")

// PageItems is Items for a page of a paged answer, which must hold a list
// (or null) at its items path: one value that is not a list is a
// wrong-shaped page (ErrNotList), never a list of one. A path that needs
// jq is read as Items reads it.
func PageItems(data any, path string) ([]any, error) {
	_, isList := data.([]any)
	var v any
	switch m := elementPath.FindStringSubmatch(path); {
	case isList:
		return Items(data, path)
	case path == "" || path == ".":
		v = data
	case fieldPath.MatchString(path):
		v = at(data, path)
	case m != nil:
		v = at(data, m[1])
	default:
		return Items(data, path)
	}
	switch v.(type) {
	case nil, []any:
		return Items(data, path)
	}
	return nil, ErrNotList
}

func asList(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	}
	return []any{v}
}

// at is the value at a path of field names, nil when a field is missing.
func at(v any, path string) any {
	for _, f := range strings.Split(path[1:], ".") {
		v = fieldOf(v, f)
	}
	return v
}

// fieldOf is one field of an object, ordered or plain; nil for anything
// else.
func fieldOf(v any, name string) any {
	switch o := v.(type) {
	case *Object:
		return o.Values[name]
	case map[string]any:
		return o[name]
	}
	return nil
}
