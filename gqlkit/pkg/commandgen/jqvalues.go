package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The values the settings' jq reads (jqshape.Value), built from the schema,
// a command's arguments and a document's selection.

type (
	jqValue   = jqshape.Value
	valueKind = jqshape.Kind
)

const (
	kindAny    = jqshape.Unknown
	kindObject = jqshape.Object
	kindList   = jqshape.List
	kindText   = jqshape.Text
	kindNumber = jqshape.Number
	kindBool   = jqshape.Bool
)

// anyValue is a value nothing is known of; every read of it passes.
var anyValue = jqshape.Any

// someNames lists names for a message.
func someNames(names []string) string { return jqshape.Names(names) }

// namedValue is a value of GraphQL type t called name in messages. object
// makes the value of an object type; nil gives it every field of the type.
func (g *generator) namedValue(name string, t *ast.Type, object func(name string, def *ast.Definition) *jqValue) *jqValue {
	if t == nil {
		return anyValue
	}
	if t.Elem != nil {
		return &jqValue{Kind: kindList, Name: name, Type: t.String(), Elem: g.namedValue(name+"[]", t.Elem, object), MayNull: !t.NonNull}
	}
	v := &jqValue{Name: name, Type: t.String(), MayNull: !t.NonNull}
	def := g.schema.Types[t.Name()]
	switch {
	case def == nil:
		return anyValue
	case def.Kind == ast.Enum:
		v.Kind, v.Enum = kindText, enumValues(def)
	case def.Kind != ast.Scalar && object != nil:
		return orNull(object(name, def), !t.NonNull)
	case def.Kind != ast.Scalar:
		return orNull(g.typeFields(name, def), !t.NonNull)
	case def.Name == "Int" || def.Name == "Float":
		v.Kind = kindNumber
	case def.Name == "String":
		v.Kind = kindText
	case def.Name == "Boolean":
		v.Kind = kindBool
	case def.Name == "ID":
		v.Scalar = true
	default:
		return anyValue // a custom scalar
	}
	return v
}

// orNull is v, a value of its own, that may be null.
func orNull(v *jqValue, may bool) *jqValue {
	if !may || v == nil || v == anyValue || v.MayNull {
		return v
	}
	out := *v
	out.MayNull = true
	return &out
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
		Kind: kindObject, Name: name, Type: def.Name,
		Field: func(n string) *jqValue {
			if n == typenameField && def.Kind != ast.InputObject {
				return &jqValue{Kind: kindText}
			}
			for _, d := range defs {
				if f := d.Fields.ForName(n); f != nil {
					return g.namedValue(joinPath(name, n), f.Type, nil)
				}
			}
			return nil
		},
		Lacks: func(n string) string {
			var names []string
			for _, d := range defs {
				for _, f := range d.Fields {
					if !strings.HasPrefix(f.Name, "__") && !slices.Contains(names, f.Name) {
						names = append(names, f.Name)
					}
				}
			}
			if len(defs) > 1 {
				return fmt.Sprintf("neither %s nor a type it may be has a field %q; they have %s", def.Name, n, someNames(names))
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
	types, kinds, defaults := map[string]*ast.Type{}, map[string]string{}, map[string]any{}
	for _, a := range c.Args {
		if _, ok := types[a.Var]; !ok || a.Field == "" {
			types[a.Var] = g.argType(c, a)
		}
		if a.Field == "" {
			defaults[a.Var] = a.Default
		}
		kinds[strings.TrimSuffix("."+a.Var+"."+a.Field, ".")] = sentKind(a)
	}
	// kindAt is the kind of an input object's field: none where a hook has
	// its flag read otherwise than its JSON is.
	kindAt := func(path string, t *ast.Type) string {
		kind := g.typeKind(t.Name())
		if k, ok := kinds[path]; ok && k != kind {
			return ""
		}
		return kind
	}
	return &jqValue{
		Kind: kindObject, Name: ".",
		Field: func(n string) *jqValue {
			t, ok := types[n]
			if !ok {
				return nil
			}
			return orNull(orDefault(g.sentValue("."+n, t, kinds["."+n], kindAt), defaults[n]), true) // or left out
		},
		Lacks: func(n string) string {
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
	items, why := jqshape.Misses(c.Paging.Items, v, false)
	if why != "" || items.Kind != kindList {
		return &jqValue{Kind: kindList, Name: ".", Elem: anyValue}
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

// alwaysAsked reports whether every object of type on answers a response key
// of the selection: a field in a fragment on another type, or one with a
// directive (@skip, @include) on it or around it, may be left out.
func alwaysAsked(set ast.SelectionSet, on, key string) bool {
	return slices.ContainsFunc(set, func(s ast.Selection) bool {
		switch v := s.(type) {
		case *ast.Field:
			return v.Alias == key && len(v.Directives) == 0
		case *ast.InlineFragment:
			return len(v.Directives) == 0 && (v.TypeCondition == "" || v.TypeCondition == on) && alwaysAsked(v.SelectionSet, on, key)
		case *ast.FragmentSpread:
			return len(v.Directives) == 0 && v.Definition != nil && v.Definition.TypeCondition == on && alwaysAsked(v.Definition.SelectionSet, on, key)
		}
		return false
	})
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
		Kind: kindObject, Name: name, Type: def.Name,
		Keys: func() []string { return sortedKeys(fields) },
		Field: func(n string) *jqValue {
			return orNull(g.selectedField(joinPath(name, n), fields[n]), !alwaysAsked(set, def.Name, n))
		},
		Lacks: func(n string) string {
			var names []string
			for k := range fields {
				names = append(names, k)
			}
			slices.Sort(names)
			why := fmt.Sprintf("the document does not select %q; it has %s", n, someNames(names))
			return why + g.whoHas(def, n)
		},
	}
}

// whoHas is the pointer to a field the document leaves out, or "": the type
// that has it, or the types an interface or union may be that do.
func (g *generator) whoHas(def *ast.Definition, field string) string {
	if field == typenameField || def.Fields.ForName(field) != nil {
		return fmt.Sprintf(" (%s has it: select it to read it)", def.Name)
	}
	if def.Kind != ast.Interface && def.Kind != ast.Union {
		return ""
	}
	var have []string
	for _, d := range g.schema.GetPossibleTypes(def) {
		if d.Kind == ast.Object && d.Fields.ForName(field) != nil {
			have = append(have, d.Name)
		}
	}
	if len(have) == 0 {
		return ""
	}
	slices.Sort(have)
	return fmt.Sprintf(" (%s has none, but of the types it may be %s: select it inside ... on %s to read it)", def.Name, has(have), have[0])
}

// has says who has a field: "Server has it", "Disk, Server have it".
func has(names []string) string {
	if len(names) == 1 {
		return names[0] + " has it"
	}
	return someNames(names) + " have it"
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
