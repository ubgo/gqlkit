package commands

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The one check of an answer's shape. Every answer a run gets (a generated
// command's, each page of a paged one, Ctx.Call's and Ctx.Query's, api
// graphql's, a lookup's) comes through send, which checks it here after
// the after hooks and before anything reads, masks or prints it: masks
// follow the fields the document selected, so a string where an object was
// asked for would print every secret in it. What the document says is
// checked at every depth: a field with a selection holds an object, a list
// of them or null; __typename is text; a leaf may hold anything, since a
// custom scalar (JSON) may. The document does not say which fields are
// lists; the command's own type (Command.Returns) does for its root field,
// and that a String, ID, Int, Float or Boolean is a plain value. A key the
// document did not ask for is left alone (an after hook may add one).

// answerNode is what the document asks for at one place of the answer.
type answerNode struct {
	// sets are the selections of the fields answered here (one key may be
	// asked for in several fragments); none for a leaf.
	sets []ast.SelectionSet
	// typename: the leaf is __typename.
	typename bool
	frags    ast.FragmentDefinitionList
	// kids are the fields by response key, read from sets when first
	// needed (a document's fragments may contain themselves).
	kids map[string]*answerNode
}

// kid is the node of a response key; nil for a key the document did not
// ask for.
func (n *answerNode) kid(key string) *answerNode {
	if n.kids == nil {
		n.kids = map[string]*answerNode{}
		for _, set := range n.sets {
			eachField(set, n.frags, func(f *ast.Field) {
				k := n.kids[responseKey(f)]
				if k == nil {
					k = &answerNode{frags: n.frags}
					n.kids[responseKey(f)] = k
				}
				k.typename = f.Name == "__typename"
				if len(f.SelectionSet) > 0 {
					k.sets = append(k.sets, f.SelectionSet)
				}
			})
		}
	}
	return n.kids[key]
}

// eachField calls fn with every field of a selection set, those of its
// fragments in place, each named fragment once. known is false when the
// document lacks a fragment it names.
func eachField(set ast.SelectionSet, frags ast.FragmentDefinitionList, fn func(*ast.Field)) (known bool) {
	known = true
	seen := map[string]bool{}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, sel := range set {
			switch x := sel.(type) {
			case *ast.Field:
				fn(x)
			case *ast.InlineFragment:
				walk(x.SelectionSet)
			case *ast.FragmentSpread:
				if seen[x.Name] {
					continue
				}
				seen[x.Name] = true
				if f := frags.ForName(x.Name); f != nil {
					walk(f.SelectionSet)
				} else {
					known = false
				}
			}
		}
	}
	walk(set)
	return known
}

// responseKey is the key a field is answered under.
func responseKey(f *ast.Field) string {
	if f.Alias != "" {
		return f.Alias
	}
	return f.Name
}

// misshape is a place where the answer is not what the document asks for:
// its path (keys of the document and list indexes, the innermost last) and
// what stands there and should.
type misshape struct {
	path      specText
	got, want specText
}

// under puts a step before a misshape's path; nil stays nil.
func (m *misshape) under(step specText) *misshape {
	if m != nil {
		m.path = step + m.path
	}
	return m
}

// check compares a value with what the document asks for there.
func (n *answerNode) check(v any) *misshape {
	if len(n.sets) == 0 {
		if n.typename && v != nil && !isText(v) {
			return &misshape{got: valueKind(v), want: "text"}
		}
		return nil
	}
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		for i, x := range t {
			if m := n.check(x); m != nil {
				return m.under(specText("").index(i))
			}
		}
		return nil
	case *output.Object:
		for _, key := range t.Keys {
			if k := n.kid(key); k != nil {
				if m := k.check(t.Values[key]); m != nil {
					return m.under(specText("").field(specText(key)))
				}
			}
		}
		return nil
	}
	return &misshape{got: valueKind(v), want: "an object or a list of them"}
}

// checkType compares a root field's value with the command's type
// (Command.Returns: "[Todo!]!"): a list where the type has one, at every
// level, and no list or object where it has a plain built-in scalar.
func checkType(typ string, leaf bool, v any) *misshape {
	typ = strings.TrimSuffix(strings.TrimSpace(typ), "!")
	list, isList := v.([]any)
	switch {
	case v == nil || typ == "":
		return nil
	case strings.HasPrefix(typ, "["):
		if !isList {
			return &misshape{got: valueKind(v), want: "a list"}
		}
		for i, x := range list {
			if m := checkType(strings.TrimSuffix(typ[1:], "]"), leaf, x); m != nil {
				return m.under(specText("").index(i))
			}
		}
		return nil
	case !leaf && isList:
		return &misshape{got: "a list", want: "an object"}
	case leaf && varKinds[typ] != "":
		if _, object := v.(*output.Object); object || isList {
			return &misshape{got: valueKind(v), want: "a plain value"}
		}
	}
	return nil
}

func isText(v any) bool { _, ok := v.(string); return ok }

// valueKind is what an answer's value is, never the value.
func valueKind(v any) specText {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "text"
	case bool:
		return "true or false"
	case []any:
		return "a list"
	case *output.Object:
		return "an object"
	}
	return "a number"
}

// admitAnswer decodes an answer's data and checks it against the request's
// document and type; a wrong shape is exit 1 (api_error) naming the place
// and the kinds, never a value. No data at all is null.
func admitAnswer(c *call, resp *Response) (any, error) {
	name := specText(c.command)
	if len(resp.Data) == 0 {
		return nil, nil
	}
	data, err := output.Decode(resp.Data)
	if err != nil {
		return nil, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: the answer's data is not JSON", name)
	}
	if data == nil {
		return nil, nil
	}
	obj, ok := data.(*output.Object)
	if !ok {
		return nil, wrongAnswer(name, &misshape{got: valueKind(data), want: "an object"})
	}
	if c.field != "" {
		v, there := obj.Get(c.field)
		if !there {
			return nil, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: the answer has no %s, the field the request asks for", name, specText(c.field))
		}
		root := specText("").field(specText(c.field))
		if m := checkType(c.returns, c.leaf, v); m != nil {
			return nil, wrongAnswer(name, m.under(root))
		}
	}
	q, err := parser.ParseQuery(&ast.Source{Input: c.doc})
	if err != nil || len(q.Operations) != 1 {
		return data, nil // the server says what is wrong with the document
	}
	n := &answerNode{sets: []ast.SelectionSet{q.Operations[0].SelectionSet}, frags: q.Fragments}
	if m := n.check(data); m != nil {
		return nil, wrongAnswer(name, m)
	}
	return data, nil
}

// wrongAnswer is the error of an answer of the wrong shape.
func wrongAnswer(name specText, m *misshape) error {
	return failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: the answer has the wrong shape: data%s is %s where the request asks for %s", name, m.path, m.got, m.want)
}

// answer is a request's answer once its shape is checked: data is the
// decoded data object (ordered), nil where the answer has none.
type answer struct {
	*Response
	data any
}

// rootValue reports whether the answer carries a non-null root field: the
// call's, or for a raw document any (every field null is a plain failure,
// not exit 11).
func (a *answer) rootValue(c *call) bool {
	obj, ok := a.data.(*output.Object)
	if !ok {
		return false
	}
	if c.field != "" {
		return obj.Values[c.field] != nil
	}
	for _, v := range obj.Values {
		if v != nil {
			return true
		}
	}
	return false
}

// value is the call's root field's value, or the whole data object when it
// names no field.
func (a *answer) value(c *call) any {
	obj, ok := a.data.(*output.Object)
	if !ok || c.field == "" {
		return a.data
	}
	return obj.Values[c.field]
}

