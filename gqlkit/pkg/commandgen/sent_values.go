package commandgen

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// What a command sends is known better than its types say: an ID goes as
// text, a scalar of the kind time as text, one of the kind int as a number.

// sentKinds are the kinds of argument whose value is of one kind however
// it is given. A string is one of an ID only: as another scalar, JSON may
// give it a number.
var sentKinds = map[string]valueKind{
	commandspec.ArgTime: kindText, commandspec.ArgDate: kindText, commandspec.ArgEnum: kindText,
	commandspec.ArgInt: kindNumber, commandspec.ArgFloat: kindNumber, commandspec.ArgBool: kindBool,
}

// idType is GraphQL's ID scalar.
const idType = "ID"

// sentValue is a value of GraphQL type t that an argument or a field of
// this kind sends, called name in messages. kindAt is the kind of a field
// of an input object in it.
func (g *generator) sentValue(name string, t *ast.Type, kind string, kindAt func(path string, t *ast.Type) string) *jqValue {
	if t == nil {
		return anyValue
	}
	if t.Elem != nil {
		return &jqValue{Kind: kindList, Name: name, Type: t.String(), Elem: g.sentValue(name+"[]", t.Elem, kind, kindAt), MayNull: !t.NonNull}
	}
	def := g.schema.Types[t.Name()]
	switch {
	case def == nil:
		return anyValue
	case def.Kind == ast.InputObject:
		v := g.typeFields(name, def)
		v.Field = func(n string) *jqValue {
			f := def.Fields.ForName(n)
			if f == nil {
				return nil
			}
			at := joinPath(name, n)
			v := g.sentValue(at, f.Type, kindAt(at, f.Type), kindAt)
			if f.DefaultValue != nil {
				if def, err := plainValue(commandspec.PlainValue(f.DefaultValue)); err == nil {
					return orNull(orDefault(v, def), true)
				}
			}
			return orNull(v, true) // a field may be left out
		}
		return v
	case def.Kind != ast.Scalar || def.BuiltIn && def.Name != idType:
		return g.namedValue(name, t, nil)
	}
	is := sentKinds[kind]
	if def.Name == idType && kind == commandspec.ArgString {
		is = kindText
	}
	if is == kindAny {
		return anyValue
	}
	return &jqValue{Kind: is, Name: name, Type: t.String(), MayNull: !t.NonNull}
}

// orDefault is v, which is def where nothing gives it: of any kind where
// the schema's default of a custom scalar is of another (a time that is 0).
func orDefault(v *jqValue, def any) *jqValue {
	is := v.Kind
	switch def.(type) {
	case string:
		is = kindText
	case float64, int64:
		is = kindNumber
	case bool:
		is = kindBool
	}
	if is != v.Kind {
		return anyValue
	}
	return v
}

// sentKind is the kind of an argument's innermost value, as Items says for
// a list of lists.
func sentKind(a *commandspec.Arg) string {
	if a.Items != nil {
		return a.Items.Kind
	}
	return a.Kind
}
