package harness

import "github.com/vektah/gqlparser/v2/ast"

// project keeps the fields of v that set asks for, in its order.
func (s *server) project(v any, typ *ast.Type, set ast.SelectionSet, doc *ast.QueryDocument) any {
	if v == nil {
		return nil
	}
	if typ.Elem != nil {
		items, ok := v.([]any)
		if !ok {
			return v
		}
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = s.project(it, typ.Elem, set, doc)
		}
		return out
	}
	obj, ok := v.(map[string]any)
	if !ok || len(set) == 0 {
		return v
	}
	concrete := typ.NamedType
	if name, ok := obj["__typename"].(string); ok {
		concrete = name
	}
	out := OrderedMap{}
	s.selectInto(&out, obj, concrete, set, doc)
	return out
}

func (s *server) selectInto(out *OrderedMap, obj map[string]any, concrete string, set ast.SelectionSet, doc *ast.QueryDocument) {
	for _, sel := range set {
		switch x := sel.(type) {
		case *ast.Field:
			s.selectField(out, obj, concrete, x, doc)
		case *ast.InlineFragment:
			if s.matches(concrete, x.TypeCondition) {
				s.selectInto(out, obj, concrete, x.SelectionSet, doc)
			}
		case *ast.FragmentSpread:
			if fr := doc.Fragments.ForName(x.Name); fr != nil && s.matches(concrete, fr.TypeCondition) {
				s.selectInto(out, obj, concrete, fr.SelectionSet, doc)
			}
		}
	}
}

func (s *server) selectField(out *OrderedMap, obj map[string]any, concrete string, x *ast.Field, doc *ast.QueryDocument) {
	if x.Name == "__typename" {
		out.Set(x.Alias, concrete)
		return
	}
	def := s.schema.Types[concrete]
	if def == nil || def.Fields.ForName(x.Name) == nil {
		return
	}
	v := s.project(obj[x.Name], def.Fields.ForName(x.Name).Type, x.SelectionSet, doc)
	// A field asked for twice, by two fragments, is one with the fields of
	// both.
	old, _ := out.get(x.Alias)
	was, isObj := old.(OrderedMap)
	if more, ok := v.(OrderedMap); ok && isObj {
		for _, kv := range more {
			was.Set(kv.Key, kv.Value)
		}
		v = was
	}
	out.Set(x.Alias, v)
}

// matches tells whether a fragment on cond is for an object of this type.
func (s *server) matches(concrete, cond string) bool {
	if cond == "" || cond == concrete {
		return true
	}
	for _, p := range s.schema.PossibleTypes[cond] {
		if p.Name == concrete {
			return true
		}
	}
	return false
}
