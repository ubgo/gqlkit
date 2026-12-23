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
	default:
		return anyValue // a custom scalar, and an ID, which may be a number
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
