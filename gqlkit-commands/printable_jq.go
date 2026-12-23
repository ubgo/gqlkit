package commands

import (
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
		return s.row(answerName)
	}
	return &jqshape.Value{Kind: jqshape.List, Name: answerName, Elem: s.row(rowName)}
}

// row is one row of the value.
func (s rowShape) row(name string) *jqshape.Value {
	switch {
	case s.made != nil:
		return s.made
	case !s.known:
		return jqshape.Any
	case s.nested:
		return &jqshape.Value{Kind: jqshape.List, Name: name, Elem: jqshape.Any}
	case s.scalar:
		return plainValue(name, s.typ)
	case s.fields == nil:
		return jqshape.Any // the rows of an empty list
	}
	return s.object(name, s.set, s.path)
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
func plainValue(name, typ string) *jqshape.Value {
	v := &jqshape.Value{Name: name, Type: typ}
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

// object is an object with the fields a selection asks for, at path below
// the root field.
func (s rowShape) object(name string, set ast.SelectionSet, path string) *jqshape.Value {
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
		Kind: jqshape.Object, Name: name, Fields: fields,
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
			return s.below(at, inner, strings.TrimPrefix(path+"."+n, "."))
		},
		Lacks: func(n string) string { return name + " has no " + n },
	}
}

// below is the value of a field: an object, a list or a plain value where
// the command's types say so, else what its selection alone tells.
func (s rowShape) below(name string, set ast.SelectionSet, path string) *jqshape.Value {
	known := s.types != nil && !s.held
	levels := 0
	if known {
		levels = s.types.lists[path]
	}
	each := name + strings.Repeat("[]", levels)
	var v *jqshape.Value
	switch {
	case len(set) > 0:
		v = s.object(each, set, path)
	case !known || s.types.any[path]:
		return jqshape.Any
	default:
		v = plainValue(each, s.types.scalars[path])
	}
	if !known {
		v.Kind = jqshape.Unknown // or a list of them
		return v
	}
	for ; levels > 0; levels-- {
		each = strings.TrimSuffix(each, "[]")
		v = &jqshape.Value{Kind: jqshape.List, Name: each, Elem: v}
	}
	return v
}
