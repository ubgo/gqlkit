package commands

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// secretsOf are the secret fields a document asks for, as paths from the
// answer's data, by the names of the fields in the schema whatever their alias.
// A condition counts only where its field is there under its own name: with an
// alias another field could stand in for it.
func (s Settings) secretsOf(document string) ([]SecretField, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil {
		return nil, err
	}
	var out []SecretField
	var walk func(set ast.SelectionSet, on, at string, depth int)
	walk = func(set ast.SelectionSet, on, at string, depth int) {
		fields := fieldsOf(doc, set, nil)
		if depth > maxDepth {
			return // a fragment that holds itself, which a server refuses
		}
		types := fieldTypes(doc, set, on, 0)
		for _, f := range fields {
			path := strings.TrimPrefix(at+"."+f.Alias, ".")
			when, secret := s.Secrets[f.Name]
			if !secret || slices.Contains(s.Public, types[f]+"."+f.Name) {
				walk(f.SelectionSet, s.Leads[types[f]][f.Name], path, depth+1)
				continue
			}
			if own, has := s.Secrets[types[f]+"."+f.Name]; has {
				when = own
			}
			if !standsFor(fields, when) {
				when = ""
			}
			out = append(out, SecretField{Path: path, When: when})
		}
	}
	for _, op := range doc.Operations {
		walk(op.SelectionSet, string(op.Operation), "", 0)
	}
	return out, nil
}

// fieldTypes is the type each field of a selection stands on, "" where nobody
// knows it: the selection's own, or that of the fragment around it.
func fieldTypes(doc *ast.QueryDocument, set ast.SelectionSet, on string, depth int) map[*ast.Field]string {
	out := map[*ast.Field]string{}
	inside := func(set ast.SelectionSet, condition string) {
		if depth < maxDepth {
			maps.Copy(out, fieldTypes(doc, set, cmp.Or(condition, on), depth+1))
		}
	}
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			out[s] = on
		case *ast.InlineFragment:
			inside(s.SelectionSet, s.TypeCondition)
		case *ast.FragmentSpread:
			if f := doc.Fragments.ForName(s.Name); f != nil {
				inside(f.SelectionSet, f.TypeCondition)
			}
		}
	}
	return out
}

const maxDepth = 100

// fieldsOf are the fields of a selection, those of its fragments in place.
func fieldsOf(doc *ast.QueryDocument, set ast.SelectionSet, in []string) []*ast.Field {
	var out []*ast.Field
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			out = append(out, s)
		case *ast.InlineFragment:
			out = append(out, fieldsOf(doc, s.SelectionSet, in)...)
		case *ast.FragmentSpread:
			if f := doc.Fragments.ForName(s.Name); f != nil && len(in) < maxDepth {
				out = append(out, fieldsOf(doc, f.SelectionSet, append(in, s.Name))...)
			}
		}
	}
	return out
}

// standsFor is whether the key name of an answer can only be the field name.
func standsFor(fields []*ast.Field, name string) bool {
	found := false
	for _, f := range fields {
		if f.Alias == name {
			if f.Name != name {
				return false
			}
			found = true
		}
	}
	return found
}

// maskIn is a copy of v, a decoded answer, with its secret fields as mask.
func maskIn(v any, fields []SecretField, mask string) any {
	for _, f := range fields {
		v = eachSecret(v, f, func(x any, public bool) any {
			if public {
				return x
			}
			return masked(x, mask)
		})
	}
	return v
}

// masked is mask in the place of a value, and in a list, however deep, in the
// place of each item: a script that reads each gets as many.
func masked(v any, mask string) any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = masked(x, mask)
		}
		return out
	}
	return mask
}

// eachSecret is v with what change makes of each value a secret field has.
// public says that the field's When is false beside it.
func eachSecret(v any, f SecretField, change func(v any, public bool) any) any {
	if f.Path == "" {
		return change(v, false)
	}
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = eachSecret(x, f, change)
		}
		return out
	case *output.Object:
		key, rest, nested := strings.Cut(f.Path, ".")
		x, ok := t.Values[key]
		if !ok {
			return v
		}
		out := &output.Object{Values: map[string]any{}}
		for _, k := range t.Keys {
			out.Set(k, t.Values[k])
		}
		if nested {
			out.Set(key, eachSecret(x, SecretField{Path: rest, When: f.When}, change))
			return out
		}
		public := f.When != "" && t.Values[f.When] == false
		if list, isList := x.([]any); isList {
			items := make([]any, len(list))
			for i, item := range list {
				items[i] = change(item, public)
			}
			out.Set(key, items)
			return out
		}
		out.Set(key, change(x, public))
		return out
	}
	return v
}

// keepSecrets makes the secret values of an answer secrets of the run: a later
// error may quote one.
func (s *secretSet) keepSecrets(v any, fields []SecretField) {
	var texts []string
	var leaves func(v any)
	leaves = func(v any) {
		switch t := v.(type) {
		case nil, bool:
		case []any:
			for _, x := range t {
				leaves(x)
			}
		case *output.Object:
			for _, x := range t.Values {
				leaves(x)
			}
		default:
			texts = append(texts, output.Text(v))
		}
	}
	for _, f := range fields {
		eachSecret(v, f, func(x any, public bool) any {
			if !public {
				leaves(x)
			}
			return x
		})
	}
	s.add(texts...)
}
