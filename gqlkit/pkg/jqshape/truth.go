package jqshape

import (
	"slices"
	"strconv"
	"strings"

	"github.com/itchyny/gojq"
)

// What a condition can be. Two kinds of value are known whole before a run:
// an enum's and a boolean's. What jq makes of them, and of two values of
// different kinds, is known too, so a condition may be seen to hold at no run.

// NeverTrue reports whether no result of the condition is true at any run
// over in, as jq says it: each is false or null, or there is none. One that
// fails at every run is not said to be: what a failure does is the caller's.
func NeverTrue(text string, in *Value) bool {
	c := &check{either: true, whole: true}
	out := c.expression(text, in)
	return c.spend() && out.fails == nil && !out.mayBeTrue()
}

// maxAmong is the most values a value is known whole by.
const maxAmong = 1000

// all are all the values v can be, null included; nil when they are not known
// or too many.
func (v *Value) all() []any {
	var out []any
	switch {
	case v.fails != nil || v.every != nil || v.Kind == None:
		return nil
	case v.null():
		return []any{nil}
	case v.among != nil:
		return v.among
	case v.exact != nil:
		return v.exact
	case v.Kind == Bool:
		out = bools()
	case v.Kind == Text && len(v.Enum) > 0 && len(v.Enum) < maxAmong:
		for _, x := range v.Enum {
			out = append(out, x)
		}
	default:
		return nil
	}
	if v.MayNull {
		out = append(out, nil)
	}
	return out
}

func truthy(x any) bool { return x != nil && x != false }

// mayBeTrue and mayBeFalse say whether v can count as true and as false.
func (v *Value) mayBeTrue() bool {
	if v.every != nil {
		return slices.ContainsFunc(v.every, (*Value).mayBeTrue)
	}
	if all := v.all(); all != nil {
		return slices.ContainsFunc(all, truthy)
	}
	return v.Kind != None
}

func (v *Value) mayBeFalse() bool {
	if v.every != nil {
		return slices.ContainsFunc(v.every, (*Value).mayBeFalse)
	}
	if all := v.all(); all != nil {
		return slices.ContainsFunc(all, func(x any) bool { return !truthy(x) })
	}
	return v.MayNull || v.Kind == Unknown
}

// boolean is a boolean that may be true, false or both. One that is neither,
// since nothing gives it, holds at no run.
func boolean(t, f bool) *Value {
	switch {
	case t && f:
		return &Value{Kind: Bool}
	case t:
		return &Value{Kind: Bool, among: []any{true}}
	}
	return &Value{Kind: Bool, among: []any{false}}
}

// both is `l and r`, or `l or r`: the right side counts only where the left
// one does not decide.
func (c *check) both(op gojq.Operator, l, r *Value) *Value {
	if !c.whole {
		return &Value{Kind: Bool}
	}
	lt, lf, rt, rf := l.mayBeTrue(), l.mayBeFalse(), r.mayBeTrue(), r.mayBeFalse()
	if op == gojq.OpAnd {
		return boolean(lt && rt, lf || lt && rf)
	}
	return boolean(lt || lf && rt, lf && rf)
}

// ranks is the order jq sorts kinds in.
var ranks = map[Kind]int{Null: 1, Bool: 2, Number: 3, Text: 4, List: 5, Object: 6}

// sure reports whether v is of its kind, or null, at every run.
func (v *Value) sure() bool {
	return v.fails == nil && !v.null() && v.every == nil && ranks[v.Kind] > 0
}

// compared is what l op r gives: of values known whole, what jq says of each
// two; of two kinds, what their order says; else true or false.
func (c *check) compared(op gojq.Operator, l, r *Value) *Value {
	if !c.whole {
		return &Value{Kind: Bool}
	}
	if ls, rs := l.all(), r.all(); ls != nil && rs != nil && len(ls)*len(rs) <= maxAmong {
		if among := c.askedAll(". "+op.String()+" $a0", ls, rs); among != nil {
			return &Value{Kind: Bool, among: among}
		}
	}
	if !l.sure() || !r.sure() || l.Kind == r.Kind {
		return &Value{Kind: Bool}
	}
	kinds := func(v *Value) []int {
		if v.MayNull {
			return []int{ranks[v.Kind], ranks[Null]}
		}
		return []int{ranks[v.Kind]}
	}
	t, f := false, false
	for _, a := range kinds(l) {
		for _, b := range kinds(r) {
			is := map[gojq.Operator]bool{gojq.OpEq: a == b, gojq.OpNe: a != b, gojq.OpGt: a > b, gojq.OpGe: a >= b, gojq.OpLt: a < b, gojq.OpLe: a <= b}[op]
			t, f = t || is, f || !is
		}
	}
	return boolean(t, f)
}

// askedAll are the values a call of jq's own gives over each of in with each
// choice of args; one that fails gives none. nil when it is not known.
func (c *check) askedAll(call string, in []any, args ...[]any) []any {
	code := compiled(call)
	if code == nil {
		return nil
	}
	out, with := []any{}, make([]any, 3)
	var each func(i int) bool
	each = func(i int) bool {
		if i < len(args) {
			return !slices.ContainsFunc(args[i], func(x any) bool {
				with[i] = x
				return !each(i + 1)
			})
		}
		return !slices.ContainsFunc(in, func(x any) bool {
			got, failed, known := run(code, x, with...)
			for _, g := range got {
				if !slices.ContainsFunc(out, func(o any) bool { return gojq.Compare(o, g) == 0 }) {
					out = append(out, g)
				}
			}
			return !c.spend() || !failed && !known || len(out) > maxAmong
		})
	}
	if !each(0) {
		return nil
	}
	return out
}

// given is what a function of results gives over in, args being all its
// arguments (nil for a closure).
func (c *check) given(name string, in *Value, args []*Value) *Value {
	out := &Value{Kind: results[name]}
	if !c.whole {
		return out
	}
	if name == "not" {
		out = boolean(in.mayBeFalse(), in.mayBeTrue())
	}
	over, calls := in.all(), 1
	may := make([][]any, len(args))
	names := make([]string, len(args))
	for i, a := range args {
		if names[i] = "$a" + strconv.Itoa(i); a != nil {
			may[i] = a.all()
		}
		calls *= len(may[i])
	}
	if over == nil || calls == 0 || calls*len(over) > maxAmong || out.Kind == Unknown {
		return out
	}
	if len(names) > 0 {
		name += "(" + strings.Join(names, "; ") + ")"
	}
	if among := c.askedAll(name, over, may...); among != nil {
		out.among = among
	}
	return out
}

// compare checks two values an expression compares: of two kinds, they are
// never equal, and one is above the other whatever they are; and an enum has
// no text but its own.
func (c *check) compare(op gojq.Operator, l, r *Value) {
	v, other := l, r
	if v.literal != "" || v.Name == "" && other.Name != "" {
		v, other = r, l
	}
	switch {
	case !v.sure() || !other.sure():
	case c.ids.add(v, other) || c.ids.add(other, v):
	case v.Kind != other.Kind && v.Name == "":
		c.miss("it compares %s with %s", v.said(), other.said())
	case v.Kind != other.Kind:
		c.miss("%s, compared with %s", v.What(), other.said())
	case op != gojq.OpEq && op != gojq.OpNe && other.literal == "" || len(v.Enum) == 0:
	case len(other.Enum) > 0:
		if !slices.ContainsFunc(v.Enum, func(x string) bool { return slices.Contains(other.Enum, x) }) {
			c.miss("%s and %s have no value in common", strings.Trim(v.Type, "!"), strings.Trim(other.Type, "!"))
		}
	default:
		if text, err := strconv.Unquote(other.literal); err == nil && !slices.Contains(v.Enum, text) {
			c.miss("%s has no value %s; it has %s", strings.Trim(v.Type, "!"), other.literal, Names(v.Enum))
		}
	}
}
