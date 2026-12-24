package commands

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
	"github.com/vektah/gqlparser/v2/ast"
)

// The shape of an answer (rowShape) as jq and templates read it: the value
// jqshape judges an expression over before the request is sent.

// answerName and rowName are how a refusal names what an expression reads.
const (
	answerName = "the answer"
	rowName    = "a row"
)

// whole is the printed value: a list of rows, or the row itself.
func (s rowShape) whole() *jqshape.Value {
	switch {
	case !s.list:
		return s.row(answerName, s.gql)
	}
	return &jqshape.Value{Kind: jqshape.List, Name: answerName, Elem: s.row(rowName, rowType(s.gql)), MayNull: mayBeNull(s.gql)}
}

// oneRow is one row of the value, as a format that prints row by row reads
// it: never null, since such a row prints nothing and is not read.
func (s rowShape) oneRow() *jqshape.Value {
	gql := s.gql
	if s.list {
		gql = rowType(gql)
	}
	return s.row(rowName, strings.TrimSuffix(gql, "!")+"!")
}

// row is one row of the value, of GraphQL type gql.
func (s rowShape) row(name, gql string) *jqshape.Value {
	switch {
	case s.made != nil:
		return s.made
	case !s.known:
		return jqshape.Any
	case s.nested:
		return &jqshape.Value{Kind: jqshape.List, Name: name, Elem: jqshape.Any, MayNull: mayBeNull(gql)}
	case s.scalar:
		return plainValue(name, s.typ, mayBeNull(gql))
	case s.fields == nil:
		return jqshape.Any // the rows of an empty list
	}
	return s.object(name, s.set, s.path, gql)
}

// judged reports whether other jq than a path of names is judged over the
// shape before it runs: a document's, whose answer no wrapper changes.
func (s rowShape) judged() bool { return !s.held && !s.wrapped }

// jqRows is the shape of the rows a path of other jq gives (Format.From);
// missing says it gives none, whatever the answer holds.
func (s rowShape) jqRows(path string) (rows rowShape, missing bool) {
	if !s.judged() {
		return rowShape{}, false
	}
	out, why, _ := jqshape.Reads(path, s.whole())
	switch {
	case why != nil:
		return rowShape{}, true
	case out.Kind == jqshape.List:
		out = out.Elem
	}
	return rowShape{made: out}, false
}

// plainValue is a value that is no object and no list, of a built-in type
// ("" and any other type: of a kind only the answer tells).
func plainValue(name, typ string, mayNull bool) *jqshape.Value {
	v := &jqshape.Value{Name: name, Type: typ, MayNull: mayNull}
	switch typ {
	case "Int", "Float":
		v.Kind = jqshape.Number
	case "Boolean":
		v.Kind = jqshape.Bool
	case "String", commandspec.ScalarEnum:
		v.Kind = jqshape.Text
	default:
		v.Scalar = true
	}
	if typ == commandspec.ScalarEnum {
		v.Type = ""
	}
	return v
}

// bareType is the named type of a GraphQL type ("Todo" of "[Todo!]!").
func bareType(gql string) string { return strings.Trim(gql, "[]!") }

// rowType is the type of a list type's items, "" for any other.
func rowType(gql string) string {
	if gql = strings.TrimSuffix(gql, "!"); strings.HasPrefix(gql, "[") {
		return gql[1 : len(gql)-1]
	}
	return ""
}

// mayBeNull reports whether a value of that type may be null; one whose type
// nothing says may.
func mayBeNull(gql string) bool { return !strings.HasSuffix(gql, "!") }

// fieldType is the GraphQL type of what a selection on type on answers under
// a key (List.Outputs), "" when the list does not say; maybe says that the
// field may be left out: a variable decides, or the object's own type.
func (s rowShape) fieldType(set ast.SelectionSet, on, key string) (gql string, maybe bool) {
	var types []string
	maybe = true
	eachOn(on, set, s.frags, func(f *ast.Field, of string, when asked) {
		if responseKey(f) != key || when == askedNever {
			return
		}
		maybe = maybe && (when != askedAlways || of != on)
		typ := s.types.outputs[of][f.Name]
		if f.Name == "__typename" {
			typ = "String!"
		}
		types = append(types, typ)
	})
	if types = slices.Compact(types); len(types) != 1 {
		return "", maybe // two types' fields under one key
	}
	return types[0], maybe
}

// object is an object with the fields a selection asks for, at path below
// the root field, of GraphQL type gql.
func (s rowShape) object(name string, set ast.SelectionSet, path, gql string) *jqshape.Value {
	var fields func() []string
	if s.judged() {
		fields = func() (names []string) {
			eachAsked(set, s.frags, func(f *ast.Field, when asked) {
				if when != askedNever {
					names = append(names, responseKey(f))
				}
			})
			return names
		}
	}
	return &jqshape.Value{
		Kind: jqshape.Object, Name: name, Fields: fields, MayNull: mayBeNull(gql),
		Field: func(n string) *jqshape.Value {
			inner, there := s.child(set, n)
			if !there {
				if !s.judged() && name != answerName && name != rowName {
					return jqshape.Any // one object of a value in hand may lack a field another has
				}
				return nil
			}
			at := "." + n
			if strings.HasPrefix(name, ".") {
				at = name + at
			}
			typ, maybe := "", true
			if s.types != nil {
				typ, maybe = s.fieldType(set, bareType(gql), n)
			}
			return s.below(at, inner, strings.TrimPrefix(path+"."+n, "."), typ, maybe)
		},
		Lacks: func(n string) string { return name + " has no " + n },
	}
}

// below is the value of a field of GraphQL type gql: an object, a list or a
// plain value where the command's types say so, else what its selection alone
// tells. maybe: the field may be left out.
func (s rowShape) below(name string, set ast.SelectionSet, path, gql string, maybe bool) *jqshape.Value {
	known := s.types != nil && !s.held
	if !known && len(set) == 0 || known && s.types.any[path] {
		return jqshape.Any
	}
	if !known {
		v := s.object(name, set, path, "")
		v.Kind = jqshape.Unknown // or a list of them
		return v
	}
	var at func(name, gql string, levels int) *jqshape.Value
	at = func(name, gql string, levels int) *jqshape.Value {
		switch {
		case levels > 0:
			return &jqshape.Value{Kind: jqshape.List, Name: name, Elem: at(name+"[]", rowType(gql), levels-1), MayNull: mayBeNull(gql)}
		case len(set) > 0:
			return s.object(name, set, path, gql)
		}
		return plainValue(name, s.leafType(path, gql), mayBeNull(gql))
	}
	v := at(name, gql, s.types.lists[path])
	v.MayNull = v.MayNull || maybe
	return v
}

// leafType is the type of a plain field as plainValue takes it: an enum, or
// the name of a built-in scalar; "" when nothing says.
func (s rowShape) leafType(path, gql string) string {
	typ := bareType(gql)
	fields, listed := s.types.outputs[typ]
	switch {
	case listed && len(fields) == 0:
		return commandspec.ScalarEnum
	case commandspec.ScalarKind(typ) != "":
		return typ
	}
	return s.types.scalars[path]
}
