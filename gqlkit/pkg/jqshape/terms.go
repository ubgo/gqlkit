package jqshape

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/itchyny/gojq"
)

// term is a term with what follows it: .name, [0], [], ?.
func (c *check) term(t *gojq.Term, in *Value, s scope) *Value {
	wrong := c.wrong
	v := c.termValue(t, in, s)
	failed := false // before the last suffix, which `?` does not catch
	for _, x := range t.SuffixList {
		switch {
		case x.Iter:
			failed = v.fails != nil
			v = c.items(v)
		case x.Index != nil:
			failed = v.fails != nil
			if v.every != nil {
				v = c.forEvery(v, func(c *check, one *Value) *Value { return c.index(x.Index, one, in, s) })
				continue
			}
			v = c.index(x.Index, v, in, s)
		case x.Optional && !failed:
			v, c.wrong = caught(v), wrong
		}
	}
	return v
}

func (c *check) termValue(t *gojq.Term, in *Value, s scope) *Value {
	switch t.Type {
	case gojq.TermTypeIdentity:
		return in
	case gojq.TermTypeNull, gojq.TermTypeTrue, gojq.TermTypeFalse, gojq.TermTypeNumber:
		return literal(t)
	case gojq.TermTypeUnary:
		return c.negated(c.term(t.Unary.Term, in, s))
	case gojq.TermTypeString:
		return c.text(t.Str, "", in, s)
	case gojq.TermTypeFormat:
		if t.Str == nil {
			return c.formatted(t.Format, in)
		}
		return c.text(t.Str, t.Format, in, s)
	case gojq.TermTypeIndex:
		return c.index(t.Index, in, in, s)
	case gojq.TermTypeFunc:
		return c.call(t.Func, in, s)
	case gojq.TermTypeObject, gojq.TermTypeArray:
		return c.made(t, in, s)
	case gojq.TermTypeIf:
		return c.branches(t.If, in, s)
	case gojq.TermTypeTry:
		return c.try(t.Try, in, s)
	case gojq.TermTypeReduce:
		over := c.gathered(t.Reduce.Query, in, s)
		s, _ = c.bind([]*gojq.Pattern{t.Reduce.Pattern}, over, in, s)
		start := c.query(t.Reduce.Start, in, s)
		c.query(t.Reduce.Update, Any, s)
		return firstFailed(over, start, Any)
	case gojq.TermTypeForeach:
		over := c.gathered(t.Foreach.Query, in, s)
		s, _ = c.bind([]*gojq.Pattern{t.Foreach.Pattern}, over, in, s)
		start := c.query(t.Foreach.Start, in, s)
		c.query(t.Foreach.Update, Any, s)
		if t.Foreach.Extract != nil {
			c.query(t.Foreach.Extract, Any, s)
		}
		return firstFailed(over, start, Any)
	case gojq.TermTypeLabel:
		return c.query(t.Label.Body, in, s)
	case gojq.TermTypeBreak:
		return &Value{Kind: None}
	case gojq.TermTypeQuery:
		return c.query(t.Query, in, s)
	}
	if in.Kind != Unknown && in.Kind != Object && in.Kind != List || in.Scalar {
		return in // `..` of a plain value is the value
	}
	return Any
}

// literal is null, true, false or a number.
func literal(t *gojq.Term) *Value {
	switch t.Type {
	case gojq.TermTypeNull:
		return &Value{Kind: Null, literal: "null", exact: []any{nil}}
	case gojq.TermTypeNumber:
		return exactly(&Value{Kind: Number, literal: t.Number}, spelledNumber(t.Number))
	}
	is := t.Type == gojq.TermTypeTrue
	return &Value{Kind: Bool, literal: strconv.FormatBool(is), exact: []any{is}}
}

// made is {...} or [...], the one value it is where it is all literals.
func (c *check) made(t *gojq.Term, in *Value, s scope) *Value {
	var out *Value
	if t.Type == gojq.TermTypeObject {
		out = c.object(t.Object, in, s)
	} else {
		elem := &Value{Kind: None}
		if t.Array.Query != nil {
			elem = c.gathered(t.Array.Query, in, s)
		}
		out = firstFailed(elem, &Value{Kind: List, Elem: elem})
	}
	if x, ok := spells(t); ok {
		return exactly(out, x)
	}
	return out
}

// gathered is what q makes of in for a part that takes any number of values
// ([q], reduce). It gives something with none of them, so where q may leave
// values out, its failure is not certain.
func (c *check) gathered(q *gojq.Query, in *Value, s scope) *Value {
	return c.unless(q, in, s, "select", "?", "empty")
}

// firstOf is what q makes of in for a part that may stop at its first value.
func (c *check) firstOf(q *gojq.Query, in *Value, s scope) *Value {
	return c.unless(q, in, s, "select", "?", "empty", ",", "[]")
}

// unless is what q makes of in, or unknown where it fails and q has one of
// the words. What q does first tells still where it has none: where that
// fails, q does.
func (c *check) unless(q *gojq.Query, in *Value, s scope, has ...string) *Value {
	may := func(text string) bool {
		return slices.ContainsFunc(has, func(w string) bool { return strings.Contains(text, w) })
	}
	v := c.query(q, in, s)
	if v.fails == nil || !may(q.String()) {
		return v
	}
	lead := leading(q)
	if may(strings.TrimSuffix(lead.String(), "[]")) {
		return Any
	}
	again := c.part()
	again.either = true
	return firstFailed(again.query(lead, in, s), Any)
}

// leading is the part of q that runs first, up to where it gives several
// values (.a[]) or catches a failure (?).
func leading(q *gojq.Query) *gojq.Query {
	for len(q.FuncDefs) == 0 {
		switch {
		case q.Term == nil && (q.Op == gojq.OpPipe || q.Op == gojq.OpComma || q.Op == gojq.OpAlt):
			q = q.Left
			continue
		case q.Term != nil && q.Term.Type == gojq.TermTypeQuery && !optional(q.Term):
			q = q.Term.Query
			continue
		case q.Term == nil:
			return q
		}
		t := *q.Term
		for i, x := range t.SuffixList {
			// .a? catches .a and nothing before it.
			if x.Optional {
				t.SuffixList = t.SuffixList[:max(i-1, 0)]
				if i == 0 {
					t = gojq.Term{Type: gojq.TermTypeIdentity}
				}
				break
			}
			if x.Iter && (i+1 == len(t.SuffixList) || !t.SuffixList[i+1].Optional) {
				t.SuffixList = t.SuffixList[:i+1]
				break
			}
		}
		return &gojq.Query{Term: &t}
	}
	return q
}

func optional(t *gojq.Term) bool {
	return slices.ContainsFunc(t.SuffixList, func(x *gojq.Suffix) bool { return x.Optional })
}

// negated is -v.
func (c *check) negated(v *Value) *Value {
	switch {
	case v.fails != nil:
		return v
	case v.null():
		return overAbsent(v)
	case v.Kind == Number && v.exact != nil:
		out := &Value{Kind: Number}
		if v.literal != "" && v.literal[0] != '-' {
			out.literal = "-" + v.literal
		}
		if got, failed, _ := run(compiled("-."), v.exact[0], nil, nil, nil); !failed && len(got) == 1 {
			return exactly(out, got[0])
		}
		return out
	case v.Kind == Unknown || v.Kind == None || v.Kind == Number:
		return &Value{Kind: Number}
	}
	return c.fail(v.kindName()+" cannot be negated", "%s, which cannot be negated", v.said())
}

// try is `try body catch catch`.
func (c *check) try(t *gojq.Try, in *Value, s scope) *Value {
	wrong := c.wrong
	body := c.query(t.Body, in, s)
	c.wrong = wrong
	if t.Catch == nil {
		return caught(body)
	}
	instead := c.query(t.Catch, Any, s)
	switch {
	case body.fails != nil:
		return instead
	case body.absent != nil && !body.absent.orFails && namesOnly.MatchString(t.Body.String()):
		return body
	}
	return Any
}

// namesOnly matches a path of field names, which cannot fail before it
// comes to the field that is not there.
var namesOnly = regexp.MustCompile(`^(\.[A-Za-z_][A-Za-z0-9_]*)+$`)

// caught is v?: nothing where v fails.
func caught(v *Value) *Value {
	switch {
	case v.fails != nil:
		return &Value{Kind: None}
	case v.absent != nil && v.absent.orFails, v.absent == nil && v.Name == "":
		return Any
	}
	return v
}

// text is a string term, its \(...) parts read too, each through the
// format before it (@csv "\(.tags)"), if any.
func (c *check) text(str *gojq.String, format string, in *Value, s scope) *Value {
	if len(str.Queries) == 0 {
		return exactly(&Value{Kind: Text, literal: strconv.Quote(str.Str)}, str.Str)
	}
	parts := make([]*Value, 0, len(str.Queries)+1)
	for _, q := range str.Queries {
		part := c.query(q, in, s)
		if format != "" && (q.Term == nil || q.Term.Type != gojq.TermTypeString) {
			part = c.formatted(format, part)
		}
		parts = append(parts, part)
	}
	return firstFailed(append(parts, &Value{Kind: Text})...)
}

// formatted is v through a format (@csv).
func (c *check) formatted(format string, v *Value) *Value {
	switch {
	case v.fails != nil || v.Kind == None:
		return v
	case v.every != nil:
		return c.forEvery(v, func(c *check, one *Value) *Value { return c.formatted(format, one) })
	case !KnownFormat(format):
		return &Value{Kind: Text} // Compile says so
	case v.null() && c.failsAll(format, v.operand()):
		return overAbsent(v)
	case c.failsAll(format, v.operand()):
		return c.fail(format+" does not take "+v.kindName(), "%s, which %s does not take", v.What(), format)
	}
	return &Value{Kind: Text}
}

// index is v.name, v["name"], v[0], v[2:3] or v[<jq>]; in is what the jq in
// the brackets reads.
func (c *check) index(x *gojq.Index, v, in *Value, s scope) *Value {
	if x.Name != "" {
		return c.field(v, x.Name)
	}
	var key *Value
	switch {
	case x.Str != nil:
		key = c.text(x.Str, "", in, s)
	case x.Start != nil:
		key = c.query(x.Start, in, s)
	}
	if key == nil {
		key = &Value{Kind: Null, exact: []any{nil}} // [:2]
	}
	end := &Value{Kind: Null, exact: []any{nil}}
	if x.End != nil {
		end = c.query(x.End, in, s)
	}
	switch {
	case v.fails != nil || v.null() || v.Kind == None:
		return v
	case key.fails != nil || end.fails != nil:
		return firstFailed(key, end)
	case key.Kind == None || end.Kind == None:
		return &Value{Kind: None}
	case x.IsSlice || x.End != nil:
		return c.slice(v, key, end)
	}
	return c.item(v, key)
}

// slice is v[from:to].
func (c *check) slice(v, from, to *Value) *Value {
	switch {
	case v.Kind == Object || v.Kind == Number || v.Kind == Bool:
		return c.fail("it takes a part of "+v.kindName(), "%s, so it has no parts", v.What())
	case c.failsAll(".[$a0:$a1]", v.operand(), from.operand(), to.operand()):
		return c.fail("it takes a part of "+cmp.Or(v.kindName(), "a value")+" from or up to what is no number", "%s, and a part of it is from a number up to a number", v.What())
	}
	v = v.orNull()
	if v.literal != "" || v.exact != nil {
		v = &Value{Kind: v.Kind, Elem: v.Elem} // not the one it was
	}
	return v
}

// item is v[key].
func (c *check) item(v, key *Value) *Value {
	switch {
	case key.Kind == Text && key.literal != "":
		if name, err := strconv.Unquote(key.literal); err == nil {
			return c.field(v, name)
		}
	case key.Kind == Number && (v.Kind == Object || v.Kind == Number || v.Kind == Bool):
		return c.fail("it reads an item of "+v.kindName(), "%s, so it has no items", v.What())
	case c.failsAll(".[$a0]", v.operand(), key.operand()):
		return c.fail("it reads "+v.kindName()+" by "+cmp.Or(key.kindName(), "a value")+", which it is not read by", "%s, which is not read by %s", v.What(), key.said())
	case key.Kind == Number || key.Kind == Unknown:
		return c.first(v)
	}
	return Any
}

// first is one item of a list; of a text, its first character, null when
// it has none.
func (c *check) first(v *Value) *Value {
	if v.Kind == List {
		c.picked = append(c.picked, v.Name)
		return v.Elem.orNull()
	}
	return Any
}

// object is {a: .x, b}: the fields it was given.
func (c *check) object(o *gojq.Object, in *Value, s scope) *Value {
	fields, known, failed := map[string]*Value{}, true, &Value{}
	var names []string
	for _, kv := range o.KeyVals {
		key := kv.Key
		switch {
		case kv.KeyString != nil:
			k := c.text(kv.KeyString, "", in, s)
			key, _ = strconv.Unquote(k.literal)
			known, failed = known && k.literal != "", firstFailed(failed, k)
		case kv.KeyQuery != nil:
			k := c.query(kv.KeyQuery, in, s)
			switch {
			case k.null():
				k = overAbsent(k)
			case k.fails == nil && k.Kind != Text && k.Kind != Unknown && k.Kind != None:
				k = c.fail(k.kindName()+" is no key of an object", "%s, which is no key of an object", k.said())
			}
			known, failed = false, firstFailed(failed, k)
		}
		var v *Value
		switch {
		case kv.Val != nil:
			v = c.query(kv.Val, in, s)
		case strings.HasPrefix(key, "$"):
			v = s.variable(key)
			key = key[1:]
		default:
			v = c.field(in, key)
		}
		failed = firstFailed(failed, v)
		fields[key] = v
		names = append(names, key)
	}
	switch {
	case failed.fails != nil:
		return failed
	case !known:
		return Any
	}
	return &Value{
		Kind: Object, Field: func(n string) *Value { return fields[n] }, Fields: func() []string { return names },
		Lacks: func(n string) string {
			return fmt.Sprintf("the object it makes has no %q; it has %s", n, Names(names))
		},
	}
}

// branches is if ... then ... elif ... else ... end. A condition that is
// null at every run never takes its branch.
func (c *check) branches(x *gojq.If, in *Value, s scope) *Value {
	var outs []*Value
	ends := false
	clause := func(cond, then *gojq.Query) {
		is, v := c.query(cond, in, s), c.query(then, in, s)
		switch {
		case ends || is.null():
		case is.fails != nil || is.Kind == None:
			outs, ends = append(outs, is), true
		default:
			outs = append(outs, v)
		}
	}
	clause(x.Cond, x.Then)
	for _, e := range x.Elif {
		clause(e.Cond, e.Then)
	}
	if last := c.query(x.Else, in, s); !ends {
		outs = append(outs, last)
	}
	out := outs[0]
	for _, v := range outs[1:] {
		out = merged(out, v)
	}
	return out
}

// Several reports whether an expression gives more than one value at every
// run (`.a, .b`): each side of its comma gives one whatever is there.
func Several(text string) bool {
	q, err := gojq.Parse(text)
	if err != nil {
		return false
	}
	for q.Term != nil && q.Term.Type == gojq.TermTypeQuery && len(q.Term.SuffixList) == 0 {
		q = q.Term.Query
	}
	return q.Term == nil && q.Op == gojq.OpComma && givesOne(q.Left) && givesOne(q.Right)
}

// givesOne reports whether a part gives a value whatever is there: a path,
// a text or a number, alone or in a comma.
func givesOne(q *gojq.Query) bool {
	if q.Term == nil {
		return q.Op == gojq.OpComma && (givesOne(q.Left) || givesOne(q.Right))
	}
	for _, x := range q.Term.SuffixList {
		if x.Iter || x.Optional {
			return false
		}
	}
	switch q.Term.Type {
	case gojq.TermTypeIdentity, gojq.TermTypeIndex, gojq.TermTypeString, gojq.TermTypeNumber:
		return true
	}
	return false
}
