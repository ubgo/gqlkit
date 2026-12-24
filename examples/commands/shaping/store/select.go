package store

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// selectFields keeps what the document asks for of the root field's
// answer, as a server would: the default selection, a --select, or a
// hook's own document. Fragments are not used by the shop's commands.
func selectFields(document string, data any) (any, error) {
	q, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil {
		return nil, fmt.Errorf("document: %w", err)
	}
	if len(q.Operations) == 0 || len(q.Operations[0].SelectionSet) == 0 {
		return nil, fmt.Errorf("document has no operation")
	}
	root, ok := q.Operations[0].SelectionSet[0].(*ast.Field)
	if !ok {
		return nil, fmt.Errorf("document's root is not a field")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var plain any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber() // each number as it is
	if err := dec.Decode(&plain); err != nil {
		return nil, err
	}
	return project(plain, root.SelectionSet), nil
}

// project keeps the selected fields of v, at every depth.
func project(v any, set ast.SelectionSet) any {
	if len(set) == 0 {
		return v
	}
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = project(item, set)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for _, sel := range set {
			if f, ok := sel.(*ast.Field); ok {
				out[f.Alias] = project(x[f.Name], f.SelectionSet)
			}
		}
		return out
	}
	return v
}
