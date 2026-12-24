package harness

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// MadeUp answers any request of a schema with two items per list and a value
// of the right kind everywhere. The second page is the last.
func MadeUp(schema *ast.Schema, kinds map[string]string) func(c *Call) any {
	m := &maker{schema: schema, kinds: kinds}
	return func(c *Call) any {
		var body struct{ Query string }
		_ = json.Unmarshal([]byte(c.Body), &body)
		doc, err := parser.ParseQuery(&ast.Source{Input: body.Query})
		if err != nil {
			return nil
		}
		m := *m
		m.doc, m.page = doc, c.N
		root := schema.Query
		if doc.Operations[0].Operation == ast.Mutation {
			root = schema.Mutation
		}
		data := m.object(root, doc.Operations[0].SelectionSet)
		b, _ := json.Marshal(OrderedMap{{"data", data}})
		return Raw{Body: string(b)}
	}
}

type maker struct {
	schema *ast.Schema
	kinds  map[string]string
	doc    *ast.QueryDocument
	page   int
	made   int
}

func (m *maker) object(d *ast.Definition, set ast.SelectionSet) OrderedMap {
	if p := m.schema.PossibleTypes[d.Name]; d.IsAbstractType() && len(p) > 0 {
		d = p[0]
	}
	out := OrderedMap{}
	m.into(&out, d, set)
	return out
}

func (m *maker) into(out *OrderedMap, d *ast.Definition, set ast.SelectionSet) {
	fits := func(cond string) bool {
		if cond == "" || cond == d.Name {
			return true
		}
		for _, p := range m.schema.PossibleTypes[cond] {
			if p.Name == d.Name {
				return true
			}
		}
		return false
	}
	for _, sel := range set {
		switch x := sel.(type) {
		case *ast.Field:
			if x.Name == "__typename" {
				out.Set(x.Alias, d.Name)
			} else if f := d.Fields.ForName(x.Name); f != nil {
				out.Set(x.Alias, m.value(f.Type, f.Name, x.SelectionSet, 0))
			}
		case *ast.InlineFragment:
			if fits(x.TypeCondition) {
				m.into(out, d, x.SelectionSet)
			}
		case *ast.FragmentSpread:
			if fr := m.doc.Fragments.ForName(x.Name); fr != nil && fits(fr.TypeCondition) {
				m.into(out, d, fr.SelectionSet)
			}
		}
	}
}

func (m *maker) value(t *ast.Type, name string, set ast.SelectionSet, n int) any {
	lower := strings.ToLower(name)
	if t.Elem != nil {
		if m.page > 2 || strings.Contains(lower, "error") {
			return []any{}
		}
		return []any{m.value(t.Elem, name, set, 1), m.value(t.Elem, name, set, 2)}
	}
	d := m.schema.Types[t.Name()]
	if d.IsCompositeType() {
		return m.object(d, set)
	}
	if d.Kind == ast.Enum {
		return d.EnumValues[0].Name
	}
	kind := m.kinds[d.Name]
	switch {
	case d.Name == "Boolean":
		return m.page < 2 || !strings.Contains(lower, "next") && !strings.Contains(lower, "more")
	case d.Name == "Int", kind == "int":
		if strings.Contains(lower, "page") {
			return 2
		}
		return 4
	case d.Name == "Float", kind == "float":
		return 2.5
	case kind == "time":
		return "2026-01-02T03:04:05Z"
	case kind == "date":
		return "2026-01-02"
	case kind == "json":
		return map[string]any{"key": n}
	case m.page > 1 && !t.NonNull && (strings.Contains(lower, "next") || strings.Contains(lower, "cursor")):
		return nil
	}
	m.made++
	made := name + "_" + strconv.Itoa(m.made)
	if lower == "value" || lower == "note" {
		made += " x" // which some formats must quote
	}
	return made
}
