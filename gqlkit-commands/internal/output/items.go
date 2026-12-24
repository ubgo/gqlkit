package output

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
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
func Items(data any, path string) ([]any, error) { return MaskedItems(data, path, "") }

// MaskedItems is Items of a value whose secrets are masked with mask. Where
// the path leads through one, or an item is one, the mask itself is the
// item: a secret row is a row still, never one left out.
//
// No items are a list with none, never nil: a Go format that writes JSON
// must not write null, nor a template's len fail.
func MaskedItems(data any, path, mask string) ([]any, error) {
	items, err := itemsAt(data, path, mask)
	if items == nil && err == nil {
		items = []any{}
	}
	return items, err
}

func itemsAt(data any, path, mask string) ([]any, error) {
	list, isList := data.([]any)
	m := elementPath.FindStringSubmatch(path)
	switch {
	case path == "" || path == ".":
		return asList(data), nil
	case isList && (m != nil || fieldPath.MatchString(path)):
		return list, nil
	case fieldPath.MatchString(path):
		return asList(maskedAt(data, path, mask)), nil
	case m != nil:
		var out []any
		for _, x := range asList(maskedAt(data, m[1], mask)) {
			out = append(out, maskedAt(x, m[2], mask)) // a null one too, as in a list of the page
		}
		return out, nil
	}
	exact := Exact(data)
	res, err := jqx.Run(path, exact, nil)
	if err != nil {
		if again, ok := withoutNulls(exact, path, err); ok {
			res, err = again, nil
		}
	}
	if err != nil && HoldsMask(data, mask) {
		return []any{mask}, nil // it led through one
	}
	if err != nil {
		return nil, err
	}
	if len(res) == 1 {
		return asList(res[0]), nil
	}
	return res, nil
}

// rowsOf is Items for a format that prints rows: without the null ones of
// a partial answer (Options.Partial).
func rowsOf(data any, path string, o Options) ([]any, error) {
	rows, err := MaskedItems(data, path, o.Mask)
	if err != nil {
		return nil, err
	}
	rows, _ = givenRows(rows, o).([]any)
	return rows, nil
}

// givenRows is data, a list of a partial answer without its null rows.
func givenRows(data any, o Options) any {
	rows, list := data.([]any)
	if !o.Partial || !list {
		return data
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r any) bool { return r == nil })
}

// PlainPath reports whether a path is read without jq: "" and ".", field
// names, one field of each element of a list.
func PlainPath(path string) bool {
	return path == "" || path == "." || fieldPath.MatchString(path) || elementPath.MatchString(path)
}

// ErrNotList is a page whose items are not a list.
var ErrNotList = errors.New("the items are not a list")

// PageItems is Items for a page of a paged answer, which must hold a list
// (or null) at its items path: one value that is not a list is a
// wrong-shaped page (ErrNotList), never a list of one. A path that needs
// jq is read as Items reads it. got is how many elements the server's page
// has.
func PageItems(data any, path string) (items []any, got int, err error) {
	_, isList := data.([]any)
	v, elements := data, elementPath.FindStringSubmatch(path)
	switch {
	case isList || path == "" || path == ".":
	case fieldPath.MatchString(path):
		v = at(data, path)
	case elements != nil:
		v = at(data, elements[1])
	default:
		items, err = Items(data, path)
		return items, len(items), err
	}
	switch v.(type) {
	case nil, []any:
		items, err = Items(data, path)
		return items, len(asList(v)), err
	}
	return nil, 0, ErrNotList
}

// PageGone reports whether the object that holds a page's items is null or
// missing: the page itself, or an object on the way to its items path. A
// list that is null (Go's nil slice) is an empty one, not a page gone. Of a
// path that needs jq, it is each list the items come from.
func PageGone(data any, path string) bool {
	if m := elementPath.FindStringSubmatch(path); m != nil {
		path = m[1]
	}
	if !fieldPath.MatchString(path) {
		if data == nil || PlainPath(path) {
			return data == nil && !PlainPath(path)
		}
		lists := jqshape.Lists(path, Shape(Exact(data)))
		return len(lists) > 0 && !slices.ContainsFunc(lists, func(l string) bool { return !PageGone(data, l) })
	}
	if i := strings.LastIndex(path, "."); i > 0 {
		data = at(data, path[:i])
	}
	return data == nil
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
func at(v any, path string) any { return maskedAt(v, path, "") }

// maskedAt is at, or the mask where one stands on the way.
func maskedAt(v any, path, mask string) any {
	for _, f := range strings.Split(path[1:], ".") {
		if isMask(v, mask) {
			return v
		}
		v = fieldOf(v, f)
	}
	return v
}

// isMask reports whether v is a secret masked whole ("" is no mask).
func isMask(v any, mask string) bool {
	s, ok := v.(string)
	return ok && mask != "" && s == mask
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
