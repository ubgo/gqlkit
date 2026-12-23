package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// answerTypes is Command.Answer: which fields of a validated document's
// selection are lists, and which hold a custom scalar, a number or a
// boolean. A root field with no selection has none, but for an enum value. Two fragments that answer one key agree on its
// lists and its scalar (GraphQL refuses the document otherwise).
func answerTypes(schema *ast.Schema, op *ast.OperationDefinition) *commandspec.AnswerTypes {
	root, ok := op.SelectionSet[0].(*ast.Field)
	if !ok {
		return nil
	}
	if len(root.SelectionSet) == 0 {
		if def := schema.Types[root.Definition.Type.Name()]; def != nil && def.Kind == ast.Enum {
			return &commandspec.AnswerTypes{Scalars: map[string]string{"": commandspec.ScalarEnum}}
		}
		return nil
	}
	out := &commandspec.AnswerTypes{}
	add := func(list *[]string, path string) {
		if !slices.Contains(*list, path) {
			*list = append(*list, path)
		}
	}
	var walk func(set ast.SelectionSet, under string)
	walk = func(set ast.SelectionSet, under string) {
		for _, s := range set {
			switch v := s.(type) {
			case *ast.InlineFragment:
				walk(v.SelectionSet, under)
			case *ast.FragmentSpread:
				walk(v.Definition.SelectionSet, under)
			case *ast.Field:
				path := under + v.Alias
				levels := 0
				for t := v.Definition.Type; t.Elem != nil; t = t.Elem {
					levels++
				}
				if levels > 0 {
					add(&out.Lists, path+strings.Repeat("[]", levels))
				}
				if def := schema.Types[v.Definition.Type.Name()]; def != nil && def.Kind == ast.Scalar && !def.BuiltIn {
					add(&out.Any, path)
				}
				if typ := v.Definition.Type.Name(); typ == "Int" || typ == "Float" || typ == "Boolean" {
					if out.Scalars == nil {
						out.Scalars = map[string]string{}
					}
					out.Scalars[path] = typ
				}
				walk(v.SelectionSet, path+".")
			}
		}
	}
	walk(root.SelectionSet, "")
	return out
}

// outputTypes adds to types the GraphQL type of every field a validated
// document asks for below its root field, by object type and field, and
// the enums among them (List.Outputs).
func outputTypes(schema *ast.Schema, op *ast.OperationDefinition, types map[string]map[string]string) {
	see := func(name string) {
		if d := schema.Types[name]; d != nil && d.Kind == ast.Enum {
			types[name] = map[string]string{}
		}
	}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, s := range set {
			switch v := s.(type) {
			case *ast.InlineFragment:
				walk(v.SelectionSet)
			case *ast.FragmentSpread:
				walk(v.Definition.SelectionSet)
			case *ast.Field:
				if v.Name != typenameField {
					on := v.ObjectDefinition.Name
					if types[on] == nil {
						types[on] = map[string]string{}
					}
					types[on][v.Name] = v.Definition.Type.String()
					see(v.Definition.Type.Name())
				}
				walk(v.SelectionSet)
			}
		}
	}
	if root, ok := op.SelectionSet[0].(*ast.Field); ok {
		see(root.Definition.Type.Name())
		walk(root.SelectionSet)
	}
}
