package commands

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The one check of an answer's shape. Every answer a run gets (a generated
// command's, each page of a paged one, Ctx.Call's and Ctx.Query's, api
// graphql's, a lookup's) comes through send, which checks it here before
// the after hooks and anything else read it (what a hook made of it is
// checked in answer_hooked.go): masks
// follow the fields the document selected, so a string where an object was
// asked for, or a key nobody asked for, would print every secret in it.
// The first is refused; the second is dropped, as if the server had
// answered what the document asks for (a fake in an app's tests often
// answers whole rows).
// What the document says is checked at every depth: a field with a
// selection holds an object, a list of them or null, and keeps no key but
// the ones selected (by any fragment: which one applies to an object is
// not known); __typename is text. The document does not say which fields are
// lists, or what a leaf holds. For a generated command's own document the
// list does: Command.Returns for the root field, Command.Answer below it.
// Elsewhere (--select, a document written by hand) a leaf may hold
// anything, as a custom scalar (JSON) always may.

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
	// types are the generated command's (nil: not known), and path the
	// field's place in them; "" for the root field, whose own type is
	// Command.Returns (checkType).
	types *answerTypes
	path  string
	// dropped is set, for the whole tree, when check dropped a key.
	dropped *bool
}

// answerTypes is a Command.Answer to look paths up in.
type answerTypes struct {
	lists map[string]int // how many list levels a field has
	any   map[string]bool
	// scalars are the types of the number and boolean fields.
	scalars map[string]string
	// outputs are List.Outputs: the GraphQL types of the fields, by the
	// object type and the field's own name.
	outputs map[string]map[string]string
}

func answerTypesOf(a *commandspec.AnswerTypes) *answerTypes {
	if a == nil {
		return nil
	}
	out := &answerTypes{lists: map[string]int{}, any: map[string]bool{}, scalars: a.Scalars}
	for _, l := range a.Lists {
		path := strings.TrimRight(l, "[]")
		out.lists[path] = strings.Count(l[len(path):], "[]")
	}
	for _, p := range a.Any {
		out.any[p] = true
	}
	return out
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
					k = &answerNode{frags: n.frags, dropped: n.dropped, types: n.types, path: strings.TrimPrefix(n.path+"."+responseKey(f), ".")}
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
// fragments in place, each named fragment once.
func eachField(set ast.SelectionSet, frags ast.FragmentDefinitionList, fn func(*ast.Field)) {
	eachAsked(set, frags, func(f *ast.Field, _ asked) { fn(f) })
}

// asked is when the server answers a selection: @skip and @include, its own
// and those of the fragments around it, may leave it out.
type asked int

const (
	askedAlways asked = iota
	askedMaybe        // a variable decides
	askedNever        // @skip(if: true), @include(if: false)
)

// eachAsked is eachField with when each field is asked for. known is false
// when the document lacks a fragment it names.
func eachAsked(set ast.SelectionSet, frags ast.FragmentDefinitionList, fn func(*ast.Field, asked)) (known bool) {
	return eachOn("", set, frags, func(f *ast.Field, _ string, when asked) { fn(f, when) })
}

// eachOn is eachAsked for a selection on type on, with the type each field
// is asked for on: that of the fragment around it, if any.
func eachOn(on string, set ast.SelectionSet, frags ast.FragmentDefinitionList, fn func(f *ast.Field, on string, when asked)) (known bool) {
	known = true
	type spread struct {
		name string
		when asked
	}
	seen := map[spread]bool{}
	var walk func(on string, set ast.SelectionSet, around asked)
	walk = func(on string, set ast.SelectionSet, around asked) {
		for _, sel := range set {
			switch x := sel.(type) {
			case *ast.Field:
				fn(x, on, max(around, askedBy(x.Directives)))
			case *ast.InlineFragment:
				walk(cmp.Or(x.TypeCondition, on), x.SelectionSet, max(around, askedBy(x.Directives)))
			case *ast.FragmentSpread:
				at := spread{x.Name, max(around, askedBy(x.Directives))}
				if seen[at] {
					continue
				}
				seen[at] = true
				if f := frags.ForName(x.Name); f != nil {
					walk(f.TypeCondition, f.SelectionSet, at.when)
				} else {
					known = false
				}
			}
		}
	}
	walk(on, set, askedAlways)
	return known
}

// askedBy is what a selection's own @skip and @include say.
func askedBy(ds ast.DirectiveList) asked {
	when := askedAlways
	for _, d := range ds {
		leaves, known := map[string]string{"skip": "true", "include": "false"}[d.Name]
		given := d.Arguments.ForName("if")
		switch {
		case !known || given == nil || given.Value == nil:
		case given.Value.Kind == ast.Variable:
			when = max(when, askedMaybe)
		case given.Value.Raw == leaves:
			when = askedNever
		}
	}
	return when
}

// asksItself reports whether a selection asks for the field at a path of
// response keys on every run, and for the very field the command's own
// selection answers there: an alias may put another field under its name.
func asksItself(set, own ast.SelectionSet, path []string) bool {
	for _, key := range path {
		name := key
		var ownInner, inner ast.SelectionSet
		eachField(own, nil, func(f *ast.Field) {
			if responseKey(f) == key {
				name, ownInner = f.Name, append(ownInner, f.SelectionSet...)
			}
		})
		always, other := false, false
		eachAsked(set, nil, func(f *ast.Field, when asked) {
			if responseKey(f) != key || when == askedNever {
				return
			}
			always, other = always || when == askedAlways, other || f.Name != name
			if when == askedAlways {
				inner = append(inner, f.SelectionSet...)
			}
		})
		if !always || other {
			return false
		}
		set, own = inner, ownInner
	}
	return true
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
	leaf := len(n.sets) == 0
	list, isList := v.([]any)
	obj, isObject := v.(*output.Object)
	switch {
	case v == nil:
		return nil
	case n.typename && leaf:
		if !isText(v) {
			return &misshape{got: valueKind(v), want: "text"}
		}
		return nil
	case n.types != nil && n.path != "":
		return n.checkTyped(v, n.types.lists[n.path])
	case leaf:
		return nil
	case isList:
		return eachItem(list, n.check)
	case isObject:
		return n.checkObject(obj)
	}
	return &misshape{got: valueKind(v), want: "an object or a list of them"}
}

// checkTyped is check for a field whose type the list knows, under levels
// more list levels.
func (n *answerNode) checkTyped(v any, levels int) *misshape {
	leaf := len(n.sets) == 0
	list, isList := v.([]any)
	obj, isObject := v.(*output.Object)
	switch {
	case v == nil || leaf && n.types.any[n.path] && levels == 0:
		return nil
	case levels > 0 && isList:
		return eachItem(list, func(x any) *misshape { return n.checkTyped(x, levels-1) })
	case levels > 0:
		return &misshape{got: valueKind(v), want: "a list"}
	case leaf && (isList || isObject):
		return &misshape{got: valueKind(v), want: "a plain value"}
	case leaf:
		return nil
	case isObject:
		return n.checkObject(obj)
	}
	return &misshape{got: valueKind(v), want: "an object"}
}

// checkObject checks every key of an object the document asks for, and
// drops the others from it.
func (n *answerNode) checkObject(o *output.Object) *misshape {
	if o.Keep(func(key string) bool { return n.kid(key) != nil }) {
		*n.dropped = true
	}
	for _, key := range o.Keys {
		k := n.kid(key)
		k.mark(o, key)
		if m := k.check(o.Values[key]); m != nil {
			return m.under(specText("").field(specText(key)))
		}
	}
	return nil
}

// mark tells the object that its field key, the node's, is a Float: a Go
// column function takes a float64 for it whatever the number is.
func (n *answerNode) mark(o *output.Object, key string) {
	if n.types != nil && n.types.scalars[n.path] == "Float" {
		o.MarkFloat(key)
	}
}

// eachItem checks every item of a list.
func eachItem(list []any, check func(any) *misshape) *misshape {
	for i, x := range list {
		if m := check(x); m != nil {
			return m.under(specText("").index(i))
		}
	}
	return nil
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
		return eachItem(list, func(x any) *misshape { return checkType(strings.TrimSuffix(typ[1:], "]"), leaf, x) })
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

// docNode is what a document asks for in the data object; nil when it does
// not parse. The root field's node has path "".
func (c *call) docNode() *answerNode {
	q, err := parser.ParseQuery(&ast.Source{Input: c.doc})
	if err != nil {
		return nil
	}
	n := &answerNode{frags: q.Fragments, dropped: new(bool)}
	for _, op := range q.Operations {
		n.sets = append(n.sets, op.SelectionSet)
	}
	if root := n.kid(c.field); root != nil {
		root.types, root.path = answerTypesOf(c.types), ""
	}
	return n
}

// admitAnswer decodes an answer's data and checks it against the request's
// document and type; a wrong shape is exit 1 (api_error) naming the place
// and the kinds, never a value. A field the document does not ask for is
// dropped, from resp.Data too. No data at all is null. n is the
// document's node (nil: the server says what is wrong with the document).
// failed: the answer came with errors or a failed status, so its root
// field may be null whatever its type.
func admitAnswer(c *call, n *answerNode, resp *Response, failed bool) (any, error) {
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
		if v == nil && !failed && strings.HasSuffix(c.returns, "!") {
			return nil, wrongAnswer(name, &misshape{path: root, got: valueKind(v), want: "a value (its type is not nullable)"})
		}
		if m := checkType(c.returns, c.leaf, v); m != nil {
			return nil, wrongAnswer(name, m.under(root))
		}
	}
	if n != nil {
		if m := n.check(data); m != nil {
			return nil, wrongAnswer(name, m)
		}
		if *n.dropped {
			if resp.Data, err = json.Marshal(data); err != nil {
				return nil, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: the answer's data cannot be written as JSON", name)
			}
		}
	}
	return data, nil
}

// wrongAnswer is the error of an answer of the wrong shape.
func wrongAnswer(name specText, m *misshape) error {
	return failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: the answer has the wrong shape: data%s is %s where the request asks for %s", name, m.path, m.got, m.want)
}

// answer is a request's answer once its shape is checked: data is the
// decoded data object (ordered), nil where the answer has none. served is
// the data as the server gave it, before an after hook changed it (hooked),
// and sent the variables as the before hooks left them.
type answer struct {
	*Response
	data, served any
	hooked       bool
	sent         map[string]any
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
func (a *answer) value(c *call) any { return rootOf(a.data, c) }

// servedValue is value of the server's own answer.
func (a *answer) servedValue(c *call) any { return rootOf(a.served, c) }

func rootOf(data any, c *call) any {
	obj, ok := data.(*output.Object)
	if !ok || c.field == "" {
		return data
	}
	return obj.Values[c.field]
}
