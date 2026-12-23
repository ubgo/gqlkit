package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/itchyny/gojq"
)

// valueKind is what a value a jq expression reads is; the text is how a
// message says it.
type valueKind string

const (
	kindAny    valueKind = "" // not known: a custom scalar, what jq works out
	kindObject valueKind = "an object"
	kindList   valueKind = "a list"
	kindText   valueKind = "text"
	kindNumber valueKind = "a number"
	kindBool   valueKind = "a boolean"
	kindNull   valueKind = "null"
	kindNone   valueKind = "nothing" // jq's empty
)

// jqValue is what is known of a value before any run: the request's
// variables, a document's answer, or what a jq expression makes of them.
type jqValue struct {
	kind valueKind
	// name is how a message names the value, with its GraphQL type:
	// ".owner.tags" and "[String!]"; "" for one the expression made.
	name, typ string
	elem      *jqValue
	// field is a field of an object, nil when it has none of that name;
	// lacks says so, naming the fields it has.
	field func(name string) *jqValue
	lacks func(name string) string
	// enum are the only texts the value can be, of the enum type typ.
	enum []string
	// literal is the value's text as jq writes it, for one the expression
	// spells (3, "OPEN", true).
	literal string
	// scalar is one plain value of a kind only the answer tells: an ID,
	// which is text or a number.
	scalar bool
}

// anyValue is a value nothing is known of; every read of it passes.
var anyValue = &jqValue{}

// what says what a value is, for a message: ".tags is a list ([String!])".
func (v *jqValue) what() string {
	name, typ := v.name, v.typ
	if name == "" {
		name = "the value"
	}
	kind := string(v.kind)
	if v.scalar {
		kind = "an ID"
	}
	if typ != "" {
		typ = " (" + typ + ")"
	}
	return name + " is " + kind + typ
}

// jqCheck reads a parsed jq expression over a value without running it and
// collects what can never work: a field the value does not have, an item
// of a plain value, a comparison with a value of another kind or with an
// enum value its type does not have. What jq works out at a run (a key it
// builds, a function of the expression's own, `..`) is not known, so
// nothing is said of it.
type jqCheck struct {
	misses []string
	// reads are the names of the fields that were found.
	reads []string
	// either lets one side of `a // b` name a field that is not there
	// while the other side reads one that is (one format over two answers).
	either bool
}

// jqScope is what a name in the expression stands for: its $variables and
// the functions it defines.
type jqScope struct {
	vars  map[string]*jqValue
	funcs map[string]bool
}

// let is the scope with $name bound to v.
func (s jqScope) let(name string, v *jqValue) jqScope {
	s.vars = maps.Clone(s.vars)
	if s.vars == nil {
		s.vars = map[string]*jqValue{}
	}
	s.vars[name] = v
	return s
}

// def is the scope with a function of the expression's own.
func (s jqScope) def(name string, args int) jqScope {
	s.funcs = maps.Clone(s.funcs)
	if s.funcs == nil {
		s.funcs = map[string]bool{}
	}
	s.funcs[name+"/"+strconv.Itoa(args)] = true
	return s
}

// jqMisses is what the expression makes of in, and why it can never work
// ("" when nothing says so). Text that does not parse is reported by
// commandspec.CheckExpressions.
func jqMisses(text string, in *jqValue, either bool) (*jqValue, string) {
	if text == "" {
		return in, ""
	}
	q, err := gojq.Parse(text)
	if err != nil {
		return anyValue, ""
	}
	c := &jqCheck{either: either}
	out := c.query(q, in, jqScope{})
	return out, strings.Join(c.misses, "; ")
}

// jqReads are the names of the fields of in the expression reads.
func jqReads(text string, in *jqValue) []string {
	q, err := gojq.Parse(text)
	if text == "" || err != nil {
		return nil
	}
	c := &jqCheck{}
	c.query(q, in, jqScope{})
	return c.reads
}

func (c *jqCheck) miss(format string, args ...any) *jqValue {
	if m := fmt.Sprintf(format, args...); !slices.Contains(c.misses, m) {
		c.misses = append(c.misses, m)
	}
	return anyValue
}

// field is a named field of v.
func (c *jqCheck) field(v *jqValue, name string) *jqValue {
	switch v.kind {
	case kindAny, kindNull, kindNone:
		if v.scalar {
			return c.miss("%s, so it has no %q", v.what(), name)
		}
		return anyValue
	case kindObject:
		f := v.field(name)
		if f == nil {
			return c.miss("%s", v.lacks(name))
		}
		c.reads = append(c.reads, f.name)
		return f
	case kindList:
		return c.miss("%s, so it has no %q; %s[] is each item", v.what(), name, v.name)
	}
	return c.miss("%s, so it has no %q", v.what(), name)
}

// items is each item of v.
func (c *jqCheck) items(v *jqValue) *jqValue {
	switch v.kind {
	case kindAny, kindNull, kindNone, kindObject:
		if v.scalar {
			return c.miss("%s, so it has no items", v.what())
		}
		return anyValue
	case kindList:
		return v.elem
	}
	return c.miss("%s, so it has no items", v.what())
}

func (c *jqCheck) query(q *gojq.Query, in *jqValue, s jqScope) *jqValue {
	if q == nil {
		return in
	}
	for _, f := range q.FuncDefs {
		s = s.def(f.Name, len(f.Args))
	}
	if q.Term != nil {
		return c.term(q.Term, in, s)
	}
	switch q.Op {
	case gojq.OpPipe:
		left := c.query(q.Left, in, s)
		if len(q.Patterns) == 0 {
			return c.query(q.Right, left, s)
		}
		return c.query(q.Right, in, s.bind(q.Patterns, left))
	case gojq.OpComma:
		return merged(c.query(q.Left, in, s), c.query(q.Right, in, s))
	case gojq.OpAlt:
		return c.alternative(q, in, s)
	case gojq.OpAnd, gojq.OpOr:
		c.query(q.Left, in, s)
		c.query(q.Right, in, s)
		return &jqValue{kind: kindBool}
	case gojq.OpEq, gojq.OpNe, gojq.OpGt, gojq.OpGe, gojq.OpLt, gojq.OpLe:
		l, r := c.query(q.Left, in, s), c.query(q.Right, in, s)
		c.compare(l, r)
		c.compare(r, l)
		return &jqValue{kind: kindBool}
	case gojq.OpAdd, gojq.OpSub, gojq.OpMul, gojq.OpDiv, gojq.OpMod:
		l, r := c.query(q.Left, in, s), c.query(q.Right, in, s)
		if l.kind == r.kind && (l.kind == kindNumber || l.kind == kindText) {
			return &jqValue{kind: l.kind}
		}
		return anyValue
	}
	return anyValue // an assignment: it may make the field it names
}

// bind is the scope inside `left as <patterns> | ...`.
func (s jqScope) bind(patterns []*gojq.Pattern, left *jqValue) jqScope {
	if len(patterns) == 1 && patterns[0].Name != "" {
		return s.let(patterns[0].Name, left)
	}
	return s // a name taken out of a value stays unknown
}

// alternative is `left // right`.
func (c *jqCheck) alternative(q *gojq.Query, in *jqValue, s jqScope) *jqValue {
	left, right := &jqCheck{either: c.either}, &jqCheck{either: c.either}
	out := merged(left.query(q.Left, in, s), right.query(q.Right, in, s))
	fine := func(x *jqCheck) bool { return c.either && len(x.misses) == 0 && len(x.reads) > 0 }
	if !fine(right) {
		for _, m := range left.misses {
			c.miss("%s", m)
		}
	}
	if !fine(left) {
		for _, m := range right.misses {
			c.miss("%s", m)
		}
	}
	c.reads = append(append(c.reads, left.reads...), right.reads...)
	return out
}

// merged is a value that is a or b.
func merged(a, b *jqValue) *jqValue {
	switch {
	case a.kind == kindNone || a.kind == kindNull:
		return b
	case b.kind == kindNone || b.kind == kindNull || a == b:
		return a
	case a.kind == kindList && b.kind == kindList:
		return &jqValue{kind: kindList, elem: merged(a.elem, b.elem)}
	case a.kind == b.kind && a.kind != kindObject:
		return &jqValue{kind: a.kind}
	}
	return anyValue
}

// compare checks v against a value the expression spells: one of another
// kind never equals it, nor does a text its enum lacks.
func (c *jqCheck) compare(v, lit *jqValue) {
	switch {
	case lit.literal == "" || v.literal != "" || v.name == "" || v.kind == kindAny || lit.kind == kindNull:
	case v.kind != lit.kind:
		c.miss("%s, compared with %s", v.what(), lit.literal)
	case len(v.enum) > 0:
		if text, err := strconv.Unquote(lit.literal); err == nil && !slices.Contains(v.enum, text) {
			c.miss("%s has no value %s; it has %s", strings.Trim(v.typ, "!"), lit.literal, someNames(v.enum))
		}
	}
}

func (c *jqCheck) term(t *gojq.Term, in *jqValue, s jqScope) *jqValue {
	v := c.termValue(t, in, s)
	for _, x := range t.SuffixList {
		switch {
		case x.Iter:
			v = c.items(v)
		case x.Index != nil:
			v = c.index(x.Index, v, in, s)
		}
	}
	return v
}

func (c *jqCheck) termValue(t *gojq.Term, in *jqValue, s jqScope) *jqValue {
	switch t.Type {
	case gojq.TermTypeIdentity:
		return in
	case gojq.TermTypeNull:
		return &jqValue{kind: kindNull, literal: "null"}
	case gojq.TermTypeTrue:
		return &jqValue{kind: kindBool, literal: "true"}
	case gojq.TermTypeFalse:
		return &jqValue{kind: kindBool, literal: "false"}
	case gojq.TermTypeNumber:
		return &jqValue{kind: kindNumber, literal: t.Number}
	case gojq.TermTypeUnary:
		c.term(t.Unary.Term, in, s)
		return &jqValue{kind: kindNumber}
	case gojq.TermTypeFormat, gojq.TermTypeString:
		return c.text(t.Str, in, s)
	case gojq.TermTypeIndex:
		return c.index(t.Index, in, in, s)
	case gojq.TermTypeFunc:
		return c.call(t.Func, in, s)
	case gojq.TermTypeObject:
		return c.object(t.Object, in, s)
	case gojq.TermTypeArray:
		elem := &jqValue{kind: kindNone}
		if t.Array.Query != nil {
			elem = c.query(t.Array.Query, in, s)
		}
		return &jqValue{kind: kindList, elem: elem}
	case gojq.TermTypeIf:
		return c.branches(t.If, in, s)
	case gojq.TermTypeTry:
		body := c.query(t.Try.Body, in, s)
		if t.Try.Catch == nil {
			return body
		}
		return merged(body, c.query(t.Try.Catch, anyValue, s))
	case gojq.TermTypeReduce:
		s = s.bind([]*gojq.Pattern{t.Reduce.Pattern}, c.query(t.Reduce.Query, in, s))
		c.query(t.Reduce.Start, in, s)
		c.query(t.Reduce.Update, anyValue, s)
	case gojq.TermTypeForeach:
		s = s.bind([]*gojq.Pattern{t.Foreach.Pattern}, c.query(t.Foreach.Query, in, s))
		c.query(t.Foreach.Start, in, s)
		c.query(t.Foreach.Update, anyValue, s)
		if t.Foreach.Extract != nil {
			c.query(t.Foreach.Extract, anyValue, s)
		}
	case gojq.TermTypeLabel:
		return c.query(t.Label.Body, in, s)
	case gojq.TermTypeBreak:
		return &jqValue{kind: kindNone}
	case gojq.TermTypeQuery:
		return c.query(t.Query, in, s)
	}
	return anyValue // `..`, a reduce: any value there is
}

// text is a string term, its \(...) parts read too.
func (c *jqCheck) text(str *gojq.String, in *jqValue, s jqScope) *jqValue {
	if str == nil {
		return &jqValue{kind: kindText}
	}
	if len(str.Queries) == 0 {
		return &jqValue{kind: kindText, literal: strconv.Quote(str.Str)}
	}
	for _, q := range str.Queries {
		c.query(q, in, s)
	}
	return &jqValue{kind: kindText}
}

// index is v.name, v["name"], v[0], v[2:3] or v[<jq>]; in is what the jq in
// the brackets reads.
func (c *jqCheck) index(x *gojq.Index, v, in *jqValue, s jqScope) *jqValue {
	if x.Name != "" {
		return c.field(v, x.Name)
	}
	var key *jqValue
	switch {
	case x.Str != nil:
		key = c.text(x.Str, in, s)
	case x.Start != nil:
		key = c.query(x.Start, in, s)
	}
	if x.IsSlice || x.End != nil {
		if x.End != nil {
			c.query(x.End, in, s)
		}
		return v
	}
	if key == nil {
		return anyValue
	}
	if name, err := strconv.Unquote(key.literal); err == nil && key.kind == kindText {
		return c.field(v, name)
	}
	if v.kind == kindList {
		return v.elem
	}
	return anyValue
}

// object is {a: .x, b}: the fields it was given.
func (c *jqCheck) object(o *gojq.Object, in *jqValue, s jqScope) *jqValue {
	fields, known := map[string]*jqValue{}, true
	var names []string
	for _, kv := range o.KeyVals {
		key := kv.Key
		switch {
		case kv.KeyString != nil:
			k := c.text(kv.KeyString, in, s)
			key, _ = strconv.Unquote(k.literal)
			known = known && k.literal != ""
		case kv.KeyQuery != nil:
			c.query(kv.KeyQuery, in, s)
			known = false
		}
		var v *jqValue
		switch {
		case kv.Val != nil:
			v = c.query(kv.Val, in, s)
		case strings.HasPrefix(key, "$"):
			v = s.variable(key)
			key = key[1:]
		default:
			v = c.field(in, key)
		}
		fields[key] = v
		names = append(names, key)
	}
	if !known {
		return anyValue
	}
	return &jqValue{
		kind: kindObject, field: func(n string) *jqValue { return fields[n] },
		lacks: func(n string) string {
			return fmt.Sprintf("the object it makes has no %q; it has %s", n, someNames(names))
		},
	}
}

// branches is if ... then ... elif ... else ... end.
func (c *jqCheck) branches(x *gojq.If, in *jqValue, s jqScope) *jqValue {
	c.query(x.Cond, in, s)
	out := c.query(x.Then, in, s)
	for _, e := range x.Elif {
		c.query(e.Cond, in, s)
		out = merged(out, c.query(e.Then, in, s))
	}
	return merged(out, c.query(x.Else, in, s))
}

// variable is the value of a $name; unknown for one bound elsewhere (a
// list value, $ENV).
func (s jqScope) variable(name string) *jqValue {
	if v := s.vars[name]; v != nil {
		return v
	}
	return anyValue
}

// jqResults are the kinds of what jq's functions give whose arguments read
// the same value as the function; any other function's arguments are not
// read.
var jqResults = map[string]valueKind{
	"not": kindBool, "type": kindText, "length": kindNumber, "utf8bytelength": kindNumber,
	"tostring": kindText, "tojson": kindText, "ascii_downcase": kindText, "ascii_upcase": kindText,
	"join": kindText, "ltrimstr": kindText, "rtrimstr": kindText, "trim": kindText, "sub": kindText, "gsub": kindText,
	"tonumber": kindNumber, "floor": kindNumber, "ceil": kindNumber, "round": kindNumber,
	"startswith": kindBool, "endswith": kindBool, "test": kindBool, "contains": kindBool, "inside": kindBool, "isempty": kindBool,
	"split": kindAny, "index": kindAny, "rindex": kindAny, "indices": kindAny, "match": kindAny, "capture": kindAny,
	"del": kindAny, "path": kindAny, "add": kindAny, "fromjson": kindAny,
	"empty": kindNone, "error": kindNone,
}

// call is a function call.
func (c *jqCheck) call(f *gojq.Func, in *jqValue, s jqScope) *jqValue {
	if strings.HasPrefix(f.Name, "$") {
		return s.variable(f.Name)
	}
	if s.funcs[f.Name+"/"+strconv.Itoa(len(f.Args))] {
		return anyValue
	}
	arg := func(i int, over *jqValue) *jqValue { return c.query(f.Args[i], over, s) }
	switch n := len(f.Args); f.Name {
	case "select":
		arg(0, in)
		return in
	case "first", "last":
		if n == 0 {
			return c.items(in)
		}
		return arg(0, in)
	case "limit":
		arg(0, in)
		return arg(1, in)
	case "has":
		if k := arg(0, in); k.kind == kindText && k.literal != "" && in.kind == kindObject {
			name, _ := strconv.Unquote(k.literal)
			c.field(in, name)
		}
		return &jqValue{kind: kindBool}
	case "IN":
		over := in
		if n == 2 {
			over = arg(0, in)
		}
		c.each(f.Args[n-1], func(q *gojq.Query) { c.compare(over, c.query(q, in, s)) })
		return &jqValue{kind: kindBool}
	}
	if v := c.itemsCall(f, in, s); v != nil {
		return v
	}
	kind, ok := jqResults[f.Name]
	if !ok {
		return anyValue
	}
	for i := range f.Args {
		arg(i, in)
	}
	return &jqValue{kind: kind}
}

// itemsCall is a call of a function that reads each item of a list, or nil
// for any other.
func (c *jqCheck) itemsCall(f *gojq.Func, in *jqValue, s jqScope) *jqValue {
	arg := func(i int, over *jqValue) *jqValue { return c.query(f.Args[i], over, s) }
	switch f.Name {
	case "map":
		return &jqValue{kind: kindList, elem: arg(0, c.items(in))}
	case "any", "all":
		switch len(f.Args) {
		case 0:
			c.items(in)
		case 1:
			arg(0, c.items(in))
		case 2:
			arg(1, arg(0, in))
		}
		return &jqValue{kind: kindBool}
	case "sort", "reverse", "unique":
		return in
	case "min", "max":
		return c.items(in)
	case "sort_by", "unique_by", "min_by", "max_by", "group_by":
		item := c.items(in)
		arg(0, item)
		switch f.Name {
		case "min_by", "max_by":
			return item
		case "group_by":
			return &jqValue{kind: kindList, elem: &jqValue{kind: kindList, elem: item}}
		}
		return in
	}
	return nil
}

// each calls do on the parts of `a, b, c`.
func (c *jqCheck) each(q *gojq.Query, do func(*gojq.Query)) {
	if q.Term == nil && q.Op == gojq.OpComma {
		c.each(q.Left, do)
		c.each(q.Right, do)
		return
	}
	if q.Term != nil && q.Term.Type == gojq.TermTypeQuery && len(q.Term.SuffixList) == 0 {
		c.each(q.Term.Query, do)
		return
	}
	do(q)
}

// maxNamed caps the names a message lists; the rest are counted.
const maxNamed = 12

// someNames lists names for a message.
func someNames(names []string) string {
	switch {
	case len(names) == 0:
		return "none"
	case len(names) > maxNamed:
		return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNamed], ", "), len(names)-maxNamed)
	}
	return strings.Join(names, ", ")
}
