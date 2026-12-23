package output

import (
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// selectionOrder is the order of the fields a table's rows were asked
// for: the response keys (an alias, else the field name) of the selection
// sel at the rows' path from (".items", "[.edges[].node]"), inline
// fragments' fields in place. A list answer is its own rows, so its
// selection is sel itself. Nil when sel is empty, does not parse, or has
// no field at the path: the answer's own order stays.
func selectionOrder(sel, from string, list bool) []string {
	if strings.TrimSpace(sel) == "" {
		return nil
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: "{ " + sel + " }"})
	if err != nil || len(doc.Operations) != 1 {
		return nil
	}
	set := doc.Operations[0].SelectionSet
	if !list {
		for _, key := range pathKeys(from) {
			if set = fieldSet(set, key); set == nil {
				return nil
			}
		}
	}
	return responseKeys(set, nil)
}

// pathKeys are the field names of a rows path: ".items" and ".page.items"
// (fieldPath), "[.edges[].node]" (elementPath); nil for "", "." and any
// other path (a jq expression).
func pathKeys(from string) []string {
	path := from
	if m := elementPath.FindStringSubmatch(from); m != nil {
		path = m[1] + m[2]
	} else if !fieldPath.MatchString(from) {
		return nil
	}
	return strings.Split(strings.TrimPrefix(path, "."), ".")
}

// fieldSet is the selection set of the field answered under key in set,
// looking into inline fragments; nil when there is none.
func fieldSet(set ast.SelectionSet, key string) ast.SelectionSet {
	for _, s := range set {
		switch x := s.(type) {
		case *ast.Field:
			if responseKey(x) == key {
				return x.SelectionSet
			}
		case *ast.InlineFragment:
			if inner := fieldSet(x.SelectionSet, key); inner != nil {
				return inner
			}
		}
	}
	return nil
}

// responseKeys appends the response keys of set's fields to keys, in order
// and once each.
func responseKeys(set ast.SelectionSet, keys []string) []string {
	for _, s := range set {
		switch x := s.(type) {
		case *ast.Field:
			if k := responseKey(x); !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		case *ast.InlineFragment:
			keys = responseKeys(x.SelectionSet, keys)
		}
	}
	return keys
}

func responseKey(f *ast.Field) string {
	if f.Alias != "" {
		return f.Alias
	}
	return f.Name
}

// inOrder sorts keys by their place in order; a key order does not name
// keeps its place after the named ones, as the answer had it.
func inOrder(keys, order []string) []string {
	if len(order) == 0 {
		return keys
	}
	rank := func(k string) int {
		if i := slices.Index(order, k); i >= 0 {
			return i
		}
		return len(order)
	}
	out := slices.Clone(keys)
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}
