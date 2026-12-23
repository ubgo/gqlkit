package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The values the settings' jq reads (jqValue), built from the schema, a
// command's arguments and a document's selection.

// namedValue is a value of GraphQL type t called name in messages. object
// makes the value of an object type; nil gives it every field of the type.
func (g *generator) namedValue(name string, t *ast.Type, object func(name string, def *ast.Definition) *jqValue) *jqValue {
	if t == nil {
		return anyValue
	}
	if t.Elem != nil {
		return &jqValue{kind: kindList, name: name, typ: t.String(), elem: g.namedValue(name+"[]", t.Elem, object)}
	}
	v := &jqValue{name: name, typ: t.String()}
	def := g.schema.Types[t.Name()]
	switch {
	case def == nil:
		return anyValue
	case def.Kind == ast.Enum:
		v.kind, v.enum = kindText, enumValues(def)
	case def.Kind != ast.Scalar && object != nil:
		return object(name, def)
	case def.Kind != ast.Scalar:
		return g.typeFields(name, def)
	case def.Name == "Int" || def.Name == "Float":
		v.kind = kindNumber
	case def.Name == "String":
		v.kind = kindText
	case def.Name == "Boolean":
		v.kind = kindBool
	case def.Name == "ID":
		v.scalar = true
	default:
		return anyValue // a custom scalar
	}
	return v
}

// typeFields is an object with every field of its type: an input object of
// the variables, or all that an answer of the type can hold (an interface's
// and a union's types' fields too).
func (g *generator) typeFields(name string, def *ast.Definition) *jqValue {
	defs := []*ast.Definition{def}
	if def.Kind == ast.Interface || def.Kind == ast.Union {
		defs = append(defs, g.schema.GetPossibleTypes(def)...)
	}
	return &jqValue{
		kind: kindObject, name: name, typ: def.Name,
		field: func(n string) *jqValue {
			if n == typenameField && def.Kind != ast.InputObject {
				return &jqValue{kind: kindText}
			}
			for _, d := range defs {
				if f := d.Fields.ForName(n); f != nil {
					return g.namedValue(joinPath(name, n), f.Type, nil)
				}
			}
			return nil
		},
		lacks: func(n string) string {
			var names []string
			for _, d := range defs {
				for _, f := range d.Fields {
					if !strings.HasPrefix(f.Name, "__") && !slices.Contains(names, f.Name) {
						names = append(names, f.Name)
					}
				}
			}
			return fmt.Sprintf("%s has no field %q; it has %s", def.Name, n, someNames(names))
		},
	}
}

// joinPath is the jq path of a field of the value at path.
func joinPath(path, field string) string {
	if path == "." {
		path = ""
	}
	return path + "." + field
}

// variables is what a jq over a command's request reads (Confirm.When):
// one key per argument's variable, of the type the schema gives it.
func (g *generator) variables(c *commandspec.Command) *jqValue {
	types := map[string]*ast.Type{}
	for _, a := range c.Args {
		if _, ok := types[a.Var]; !ok || a.Field == "" {
			types[a.Var] = g.argType(c, a)
		}
	}
	return &jqValue{
		kind: kindObject, name: ".",
		field: func(n string) *jqValue {
			t, ok := types[n]
			if !ok {
				return nil
			}
			return g.namedValue("."+n, t, nil)
		},
		lacks: func(n string) string {
			var names []string
			for v := range types {
				names = append(names, v)
			}
			slices.Sort(names)
			return fmt.Sprintf("the command has no variable %q; it has %s", n, someNames(names))
		},
	}
}

// argType is the GraphQL type of an argument's variable: its own, or its
// whole object's for a field of one; nil when nothing says (an argument a
// hook added with no type).
func (g *generator) argType(c *commandspec.Command, a *commandspec.Arg) *ast.Type {
	if a.Field == "" {
		return parseType(a.Type)
	}
	if op := g.ops[c]; op != nil {
		if arg := op.Field.Arguments.ForName(a.Var); arg != nil {
			return arg.Type
		}
	}
	return nil
}

// parseType reads a GraphQL type as written ("[ID!]!"), or nil.
func parseType(s string) *ast.Type {
	if s == "" {
		return nil
	}
	q, err := parser.ParseQuery(&ast.Source{Input: "query($v: " + s + ") { v }"})
	if err != nil || len(q.Operations) != 1 || len(q.Operations[0].VariableDefinitions) != 1 {
		return nil
	}
	return q.Operations[0].VariableDefinitions[0].Type
}

// answer is the value a command's document answers under its root field,
// called "." in messages; nil when the document does not ask for it.
func (g *generator) answer(c *commandspec.Command) *jqValue {
	q := g.docs[c.Document]
	if q == nil || len(q.Operations) == 0 {
		return anyValue
	}
	return g.selectedField(".", fieldsUnder(q.Operations[0].SelectionSet)[c.Field])
}

// printed is what a command's formats print: its answer, for a paged
// command its pages' items.
func (g *generator) printed(c *commandspec.Command) *jqValue {
	return pageItems(c, g.answer(c))
}

// printable is printed with every field --select could ask for.
func (g *generator) printable(c *commandspec.Command) *jqValue {
	q := g.docs[c.Document]
	if q == nil || len(q.Operations) == 0 {
		return anyValue
	}
	fields := fieldsUnder(q.Operations[0].SelectionSet)[c.Field]
	if len(fields) == 0 || fields[0].Definition == nil {
		return anyValue
	}
	return pageItems(c, g.namedValue(".", fields[0].Definition.Type, nil))
}

// pageItems is the items of a page of a paged command, or v itself.
func pageItems(c *commandspec.Command, v *jqValue) *jqValue {
	if v == nil {
		return anyValue
	}
	if c.Paging == nil {
		return v
	}
	items, why := jqMisses(c.Paging.Items, v, false)
	if why != "" || items.kind != kindList {
		return &jqValue{kind: kindList, name: ".", elem: anyValue}
	}
	return items
}

// fieldsUnder is a selection's fields by response key, its fragments' in
// place; a key asked for twice has both.
func fieldsUnder(set ast.SelectionSet) map[string][]*ast.Field {
	out := map[string][]*ast.Field{}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, s := range set {
			switch v := s.(type) {
			case *ast.Field:
				out[v.Alias] = append(out[v.Alias], v)
			case *ast.InlineFragment:
				walk(v.SelectionSet)
			case *ast.FragmentSpread:
				if v.Definition != nil {
					walk(v.Definition.SelectionSet)
				}
			}
		}
	}
	walk(set)
	return out
}

// selectedField is the value the fields of one response key answer, nil
// for none.
func (g *generator) selectedField(name string, fields []*ast.Field) *jqValue {
	if len(fields) == 0 {
		return nil
	}
	if fields[0].Definition == nil {
		return anyValue
	}
	var set ast.SelectionSet
	for _, f := range fields {
		set = append(set, f.SelectionSet...)
	}
	return g.namedValue(name, fields[0].Definition.Type, func(name string, def *ast.Definition) *jqValue {
		return g.selected(name, def, set)
	})
}

// selected is an object of type def with the fields a selection asks for.
func (g *generator) selected(name string, def *ast.Definition, set ast.SelectionSet) *jqValue {
	fields := fieldsUnder(set)
	return &jqValue{
		kind: kindObject, name: name, typ: def.Name,
		field: func(n string) *jqValue { return g.selectedField(joinPath(name, n), fields[n]) },
		lacks: func(n string) string {
			var names []string
			for k := range fields {
				names = append(names, k)
			}
			slices.Sort(names)
			why := fmt.Sprintf("the document does not select %q; it has %s", n, someNames(names))
			if g.typeFields(name, def).field(n) != nil {
				why += fmt.Sprintf(" (%s has it: select it to read it)", def.Name)
			}
			return why
		},
	}
}

// data is the data object a checked document answers.
func (g *generator) data(doc string) *jqValue {
	q := g.docs[doc]
	if q == nil || len(q.Operations) == 0 {
		return anyValue
	}
	op := q.Operations[0]
	root := g.schema.Query
	if op.Operation == ast.Mutation {
		root = g.schema.Mutation
	}
	if root == nil {
		return anyValue
	}
	return g.selected(".", root, op.SelectionSet)
}
