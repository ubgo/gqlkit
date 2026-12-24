// Package jqshape reads a jq expression, or a Go template, over what is
// known of a value before any run: the types a GraphQL document answers.
// The generator reports what an expression can never read (Misses), and
// the runner refuses, before a request is sent, one that fails or finds
// nothing at every run (Reads).
package jqshape

import (
	"fmt"
	"slices"
	"strings"
)

// Kind is what a value a jq expression reads is; the text is how a
// message says it.
type Kind string

// The kinds of values.
const (
	Unknown Kind = "" // not known: a custom scalar, what jq works out
	Object  Kind = "an object"
	List    Kind = "a list"
	Text    Kind = "text"
	Number  Kind = "a number"
	Bool    Kind = "a boolean"
	Null    Kind = "null"
	None    Kind = "nothing" // jq's empty
)

// Value is what is known of a value before any run: the request's
// variables, a document's answer, or what a jq expression makes of them.
type Value struct {
	Kind Kind
	// Name is how a message names the value, and Type its GraphQL type:
	// ".owner.tags" and "[String!]"; "" for one the expression made.
	Name, Type string
	// Elem is each item of a list.
	Elem *Value
	// Field is a field of an object, nil when it has none of that name;
	// Lacks says so, naming the fields it has. An Unknown value with a
	// Field is an object or a list of them.
	Field func(name string) *Value
	Lacks func(name string) string
	// Fields are the names Field knows, where they are all of them.
	Fields func() []string
	// Keys are the names a sample of the object has (CountedBy).
	Keys func() []string
	// Enum are the only texts the value can be, of the enum type Type.
	Enum []string
	// Scalar is one plain value of a kind only the answer tells: an ID,
	// which is text or a number.
	Scalar bool

	// MayNull: null may stand in the value's place (a nullable field, one a
	// fragment or a directive may leave out).
	MayNull bool

	// every: the value is each of these in turn (an object's .[]).
	every []*Value
	// literal is the value's text as jq writes it, for one the expression
	// spells (3, "OPEN", true).
	literal string
	// exact is the one value it is, for one made of literals alone.
	exact []any
	// among are all the values it can be, null included, for one jq made of
	// others that are known whole (all).
	among []any
	// fails: the expression fails at every run, wherever there is a value
	// to read at all, and absent: it finds null at every run, for the
	// field it reads is not there.
	fails, absent *Reason
}

// Reason is why an expression reads nothing: in full, with the names it
// uses, and with none of the expression's words, for one a person typed.
type Reason struct {
	Full, Plain string
	// orFails: at some runs it fails instead (the value is a list, or
	// another branch is taken).
	orFails bool
}

// Any is a value nothing is known of; every read of it passes.
var Any = &Value{}

// What says what a value is, for a message: ".tags is a list ([String!])".
func (v *Value) What() string {
	name, typ := v.Name, v.Type
	if name == "" {
		name = "the value"
	}
	if typ != "" {
		typ = " (" + typ + ")"
	}
	return name + " is " + v.kindName() + typ
}

func (v *Value) kindName() string {
	switch {
	case v.Scalar && strings.Trim(v.Type, "!") == "ID":
		return "an ID"
	case v.Scalar:
		return "a plain value"
	}
	return string(v.Kind)
}

// null reports whether the value is null at every run.
func (v *Value) null() bool { return v.absent != nil || v.Kind == Null }

// orFailing is a value that is not there, or whose reading fails.
func (v *Value) orFailing() *Value {
	why := *v.absent
	why.orFails = true
	return &Value{absent: &why}
}

// orNull is v, or null: an item of a list that may have none.
func (v *Value) orNull() *Value {
	switch {
	case v == nil || v.MayNull || v.fails != nil || v.null() || v.every != nil:
		return v
	case v.Kind == None:
		return &Value{Kind: Null}
	}
	may := *v
	if all := v.all(); all != nil {
		may.among = append(slices.Clone(all), nil)
	}
	may.MayNull, may.literal, may.exact = true, "", nil
	return &may
}

// piece is a value of v's kind that is not v: a part of it, or its items in
// another order.
func (v *Value) piece() *Value {
	out := *v
	out.literal, out.exact, out.among, out.Enum = "", nil, nil, nil
	return &out
}

// merged is a value that is a or b.
func merged(a, b *Value) *Value {
	switch {
	case a.fails != nil || b.fails != nil || a.absent != nil || b.absent != nil:
		return mergedMiss(a, b)
	case a.Kind == None:
		return b
	case b.Kind == None || a == b:
		return a
	case a.Kind == Null:
		return b.orNull()
	case b.Kind == Null:
		return a.orNull()
	case a.Kind == List && b.Kind == List && a.Elem != nil && b.Elem != nil:
		return &Value{Kind: List, Elem: merged(a.Elem, b.Elem), MayNull: a.MayNull || b.MayNull}
	case a.Kind == b.Kind && a.Kind != Object && a.Kind != List:
		return &Value{Kind: a.Kind, Scalar: a.Scalar && b.Scalar, MayNull: a.MayNull || b.MayNull}
	}
	return Any
}

// mergedMiss is merged where one of the two fails or is not there.
func mergedMiss(a, b *Value) *Value {
	switch {
	case a.fails != nil && b.fails != nil, a.absent != nil && b.absent != nil:
		return a
	case a.fails != nil && b.absent != nil:
		return b.orFailing()
	case b.fails != nil && a.absent != nil:
		return a.orFailing()
	}
	return Any
}

// maxNamed caps the names a message lists; the rest are counted.
const maxNamed = 12

// Names lists names for a message.
func Names(names []string) string {
	switch {
	case len(names) == 0:
		return "none"
	case len(names) > maxNamed:
		return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNamed], ", "), len(names)-maxNamed)
	}
	return strings.Join(names, ", ")
}
