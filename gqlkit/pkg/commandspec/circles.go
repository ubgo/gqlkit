package commandspec

import (
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// circles refuses values whose fallbacks need each other: none of them can
// ever be looked up, so a run that asks for one could only wait for itself.
// A resolver's Uses lead to values and no value to a resolver, so every
// circle is one of values.
func (ck *checker) circles() {
	done := map[string]bool{}
	var walk func(path []string, name string)
	walk = func(path []string, name string) {
		if at := slices.Index(path, name); at >= 0 {
			circle := path[at:]
			first := slices.Index(circle, slices.Min(circle))
			names := slices.Concat(circle[first:], circle[:first+1])
			ck.bad("Values: fallbacks need each other in a circle: %s; make a variable that may be missing nullable (ID, not ID!), or give one of the values a Default", strings.Join(names, " > "))
			return
		}
		if done[name] {
			return
		}
		for _, next := range fallbackNeeds(ck.list, name) {
			walk(append(slices.Clone(path), name), next)
		}
		done[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(ck.list.Values)) {
		walk(nil, name)
	}
}

// fallbackNeeds are the values a value's fallback query cannot be sent
// without: those of its non-null variables. A Default stands before the
// fallback, which is then never sent.
func fallbackNeeds(l *List, name string) []string {
	v := l.Values[name]
	if v == nil || v.Fallback == nil || v.Default != nil {
		return nil
	}
	q, err := parser.ParseQuery(&ast.Source{Input: v.Fallback.Query})
	if err != nil {
		return nil // the generator checks documents
	}
	var out []string
	for _, op := range q.Operations {
		for _, d := range op.VariableDefinitions {
			if _, isValue := l.Values[d.Variable]; isValue && d.Type.NonNull {
				out = append(out, d.Variable)
			}
		}
	}
	return out
}
