package jqshape

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/itchyny/gojq"
)

// check reads a parsed jq expression over a value without running it and
// collects what can never work: a field the value does not have, an item
// of a plain value, a comparison with a value of another kind or with an
// enum value its type does not have. What jq works out at a run (a key it
// builds, `..`) is not known, so nothing is said of it.
//
// The value it gives back says more of a run: one that fails or is null
// whatever the answer holds (Value.fails, Value.absent). A `//`, a `?`, a
// try or an if may make something of a field that is not there, which is
// a miss and still prints.
type check struct {
	misses []string
	// reads are the names of the fields that were found.
	reads []string
	// lists are the names of the fields read that are lists, iterated those
	// of the lists whose items were read, picked where one item was.
	lists, iterated, picked []string
	// either lets one side of `a // b` name a field that is not there
	// while the other side reads one that is (one format over two answers).
	either bool
	// ids are the comparisons of the IDs a command sends.
	ids *idCompares
	// depth is how many functions of the expression's own are being read.
	depth int
	// wrong is the first argument that no value can make right, outside a
	// try or a `?`: it is a mistake also where a run may never come to it
	// (wrongArgument).
	wrong *Reason
	// tries counts what the whole expression has asked and read (spend).
	tries *int
}

// Misses is what the expression makes of in, and why it can never work
// ("" when nothing says so). either lets one side of `a // b` name a
// field that is not there. Text that does not parse is reported by
// commandspec.CheckExpressions.
func Misses(text string, in *Value, either bool) (*Value, string) {
	c := &check{either: either, ids: &idCompares{text: map[string]bool{}}}
	out := c.expression(text, in)
	for _, x := range c.ids.numbers {
		if !c.ids.text[x.name] {
			c.miss("%s", x.why)
		}
	}
	return out, strings.Join(c.misses, "; ")
}

// Reads is what the expression makes of in at a run, and why it fails or
// finds null at every one (nil when it may find something). An expression
// that fails says so only for a value that is there: over null, or over a
// list with no items, it may print nothing; but an argument no value can
// make right (a pattern that is none) is said wherever it stands. fails
// tells the two apart.
func Reads(text string, in *Value) (out *Value, why *Reason, fails bool) {
	c := &check{either: true}
	out = c.expression(text, in)
	if !c.spend() {
		return Any, nil, false // too long to be read to its end
	}
	if why = cmp.Or(out.fails, c.wrong); why != nil {
		return out, why, true
	}
	return out, out.absent, false
}

// Fields are the names of the fields of in the expression reads
// (Value.Name), in the order it reads them.
func Fields(text string, in *Value) []string {
	if text == "" {
		return nil
	}
	c := &check{}
	c.expression(text, in)
	return c.reads
}

// Lists are the lists of in, itself an object, that what the expression
// gives comes from, as paths of field names (".data.rows"), each once: those
// whose items it reads, the outer one of a list in a list, else those it
// reads whole or a part of. What it makes of the items does not matter, so
// the lists tell how much an answer held before it was filtered. None when
// that is a list inside one item of another (.groups[0].rows).
func Lists(text string, in *Value) []string {
	c := &check{}
	c.expression(text, in)
	from := c.iterated
	if len(from) == 0 {
		from = c.lists
	}
	var out []string
	for _, name := range from {
		name, _, _ = strings.Cut(name, "[]")
		inOne := slices.Contains(c.picked, name) && !slices.Contains(c.iterated, name) &&
			slices.ContainsFunc(c.lists, func(l string) bool { return strings.HasPrefix(l, name+"[]") })
		if !inOne && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// NoName is the kind of value the expression gives at every run where that
// is one no variable is named by (a number, a list, an object), or "".
func NoName(text string, in *Value) string {
	switch out := (&check{either: true}).expression(text, in); out.Kind {
	case Number, List, Object:
		return string(out.Kind)
	}
	return ""
}

// Nothing reports whether the expression gives no value, or null, at every
// run over in.
func Nothing(text string, in *Value) bool {
	out := (&check{either: true}).expression(text, in)
	return out.Kind == None || out.null()
}

func (c *check) expression(text string, in *Value) *Value {
	if text == "" {
		return in
	}
	q, err := gojq.Parse(text)
	if err != nil {
		return Any
	}
	return c.query(q, in, scope{})
}

func (c *check) miss(format string, args ...any) string {
	m := fmt.Sprintf(format, args...)
	if !slices.Contains(c.misses, m) {
		c.misses = append(c.misses, m)
	}
	return m
}

// fail is a miss that ends every run with an error; plain says it with no
// name of the expression's.
func (c *check) fail(plain, format string, args ...any) *Value {
	return &Value{fails: &Reason{Full: c.miss(format, args...), Plain: plain}}
}

// absentPlain says a field that is not there without its name.
const absentPlain = "it reads a field the answer does not have"

// field is a named field of v.
func (c *check) field(v *Value, name string) *Value {
	switch {
	case v.fails != nil || v.null() || v.Kind == None:
		return v
	case v.Field != nil:
		if f := v.Field(name); f != nil {
			c.reads = append(c.reads, f.Name)
			if f.Kind == List {
				c.lists = append(c.lists, f.Name)
			}
			if v.MayNull {
				return f.orNull()
			}
			return f
		}
		return &Value{absent: &Reason{Full: c.miss("%s", v.Lacks(name)), Plain: absentPlain, orFails: v.Kind == Unknown}}
	case v.Kind == List:
		return c.fail("it reads a field of a list", "%s, so it has no %q; %s[] is each item", v.What(), name, v.Name)
	case v.Kind == Unknown && !v.Scalar:
		return Any
	}
	return c.fail("it reads a field of "+v.kindName(), "%s, so it has no %q", v.What(), name)
}

// items is each item of v.
func (c *check) items(v *Value) *Value {
	switch {
	case v.fails != nil || v.Kind == None:
		return v
	case v.null():
		return overAbsent(v)
	case v.Kind == List:
		if v.Name != "" {
			c.iterated = append(c.iterated, v.Name)
		}
		return v.Elem
	case v.Kind == Object && v.Fields != nil:
		each := &Value{}
		for _, n := range v.Fields() {
			each.every = append(each.every, v.Field(n))
		}
		return each
	case v.Kind == Object || v.Kind == Unknown && !v.Scalar:
		return Any
	}
	return c.fail("it reads the items of "+v.kindName(), "%s, so it has no items", v.What())
}

// overAbsent is what fails over v, which is null at every run.
func overAbsent(v *Value) *Value {
	why := Reason{Full: "null has no items and cannot be worked with", Plain: "it works with null"}
	if v.absent != nil {
		why = Reason{Full: v.absent.Full, Plain: v.absent.Plain}
	}
	return &Value{fails: &why}
}

// query is what a part of the expression makes of in. Nothing runs over a
// value that failed, and what is null at every run is run for real.
func (c *check) query(q *gojq.Query, in *Value, s scope) *Value {
	if q == nil {
		return in
	}
	if !c.spend() {
		return Any
	}
	if in.every != nil {
		return c.forEvery(in, func(c *check, v *Value) *Value { return c.query(q, v, s) })
	}
	out := c.read(q, in, s)
	switch {
	case in.fails != nil || in.Kind == None:
		return in
	case in.null():
		return overNull(q, in, out)
	}
	return out
}

// took adds what a part of the expression, read on its own, reads, and what
// is wrong with it.
func (c *check) took(part *check) {
	c.wrong = cmp.Or(c.wrong, part.wrong)
	c.reads = append(c.reads, part.reads...)
	c.lists = append(c.lists, part.lists...)
	c.iterated = append(c.iterated, part.iterated...)
	c.picked = append(c.picked, part.picked...)
}

// forEvery reads each of the values v is in turn: one that fails ends the
// run. It is no miss: which fields an object has is not what .[] is for.
func (c *check) forEvery(v *Value, read func(*check, *Value) *Value) *Value {
	var outs []*Value
	for _, one := range v.every {
		sub := c.part()
		outs = append(outs, read(sub, one))
		c.took(sub)
	}
	return firstFailed(append(outs, &Value{every: outs})...)
}

func (c *check) read(q *gojq.Query, in *Value, s scope) *Value {
	for _, f := range q.FuncDefs {
		s = s.def(f)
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
		inner, bound := c.bind(q.Patterns, left, in, s)
		return firstFailed(left, bound, c.query(q.Right, in, inner))
	case gojq.OpComma:
		l, r := c.query(q.Left, in, s), c.query(q.Right, in, s)
		return firstFailed(l, r, merged(l, r))
	case gojq.OpAlt:
		return c.alternative(q, in, s)
	case gojq.OpAnd, gojq.OpOr:
		// The right side runs only where the left one does not decide.
		l := c.query(q.Left, in, s)
		c.query(q.Right, in, s)
		return firstFailed(l, &Value{Kind: Bool})
	case gojq.OpEq, gojq.OpNe, gojq.OpGt, gojq.OpGe, gojq.OpLt, gojq.OpLe:
		l, r := c.query(q.Left, in, s), c.query(q.Right, in, s)
		c.compare(l, r)
		c.compare(r, l)
		return firstFailed(l, r, &Value{Kind: Bool})
	case gojq.OpAdd, gojq.OpSub, gojq.OpMul, gojq.OpDiv, gojq.OpMod:
		return c.arithmetic(q.Op, c.query(q.Left, in, s), c.query(q.Right, in, s))
	}
	// An assignment: it may make the field it names, but only in an object.
	left := c.part()
	left.either = false
	out := left.query(q.Left, in, s)
	c.took(left)
	return firstFailed(out, Any)
}

// firstFailed is the first of the values that fails at every run, or the
// last one.
func firstFailed(vs ...*Value) *Value {
	for _, v := range vs {
		if v.fails != nil {
			return v
		}
	}
	return vs[len(vs)-1]
}

// maxTimes is the largest number a text is repeated for to see what it gives.
const maxTimes = 1000

// arithmetic is l op r.
func (c *check) arithmetic(op gojq.Operator, l, r *Value) *Value {
	switch {
	case l.fails != nil || r.fails != nil:
		return firstFailed(l, r)
	case l.Kind == None || r.Kind == None:
		return &Value{Kind: None}
	case l.null() || r.null():
		if op != gojq.OpAdd {
			if l.null() {
				return overAbsent(l)
			}
			return overAbsent(r)
		}
		if l.null() && r.null() {
			return l
		}
		return Any // the other side as it is
	}
	call, a, b := ". "+op.String()+" $a0", l.operand(), r.operand()
	if op == gojq.OpMul {
		a.may, b.may = notLong(a.may), notLong(b.may)
	}
	if c.failsAll(call, a, b) {
		if l.Kind == Number && r.Kind == Number {
			return c.fail("it divides by zero", "%s %s %s divides by zero", l.said(), op, r.said())
		}
		return c.fail(fmt.Sprintf("%s and %s do not go together with %s", l.kindName(), r.kindName(), op),
			"%s and %s: %s takes no such two", l.said(), r.said(), op)
	}
	if l.Kind != r.Kind || l.Kind != Number && (l.Kind != Text || op != gojq.OpAdd) {
		return Any
	}
	out := &Value{Kind: l.Kind, MayNull: l.MayNull && r.MayNull}
	if l.exact != nil && r.exact != nil {
		if got, failed, known := run(compiled(call), a.may[0], b.may[0], nil, nil); known && !failed && len(got) == 1 {
			return exactly(out, got[0])
		}
	}
	return out
}

// notLong are the values with no number that would repeat a text for long.
func notLong(vs []any) []any {
	out := slices.Clone(vs)
	for i, v := range out {
		if f, is := v.(float64); is && f > maxTimes {
			out[i] = maxTimes
		} else if n, is := v.(int); is && n > maxTimes {
			out[i] = maxTimes
		}
	}
	return out
}

// said is what a value is, or what the expression spells.
func (v *Value) said() string {
	if v.literal != "" {
		return v.literal
	}
	if v.Name == "" {
		return cmp.Or(v.kindName(), "a value")
	}
	return v.What()
}

// alternative is `left // right`.
func (c *check) alternative(q *gojq.Query, in *Value, s scope) *Value {
	left, right := c.part(), c.part()
	left.ids, right.ids = c.ids, c.ids
	l, r := left.query(q.Left, in, s), right.query(q.Right, in, s)
	fine := func(x *check) bool { return c.either && len(x.misses) == 0 && len(x.reads) > 0 }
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
	c.took(left)
	c.took(right)
	if l.fails != nil {
		// gojq does not go on to the right side after an error, but does
		// where the left gives no value.
		again := c.part()
		again.either = true
		return again.unless(q.Left, in, s, "select", "?", "empty", "[]")
	}
	if l.null() || l.Kind == None || l.literal == "false" {
		return r
	}
	return merged(l, r)
}

// idCompares are the IDs, sent as text, an expression compares with text
// and with numbers. One that tries both spellings (.id == "1" or .id == 1)
// works; one that knows the number only never does.
type idCompares struct {
	text    map[string]bool
	numbers []idCompare
}

type idCompare struct{ name, why string }

// add notes a comparison of an ID that is text with a value of a kind, and
// reports whether it was one.
func (i *idCompares) add(v, lit *Value) bool {
	if i == nil || v.Kind != Text || strings.Trim(v.Type, "!") != "ID" {
		return false
	}
	switch lit.Kind {
	case Text:
		i.text[v.Name] = true
	case Number:
		i.numbers = append(i.numbers, idCompare{v.Name, fmt.Sprintf("%s, compared with %s", v.What(), lit.literal)})
	default:
		return false
	}
	return true
}

// compare checks v against a value the expression spells: one of another
// kind never equals it, nor does a text its enum lacks.
func (c *check) compare(v, lit *Value) {
	switch {
	case lit.literal == "" || v.literal != "" || v.Name == "" || v.Kind == Unknown || lit.Kind == Null:
	case c.ids.add(v, lit):
	case v.Kind != lit.Kind:
		c.miss("%s, compared with %s", v.What(), lit.literal)
	case len(v.Enum) > 0:
		if text, err := strconv.Unquote(lit.literal); err == nil && !slices.Contains(v.Enum, text) {
			c.miss("%s has no value %s; it has %s", strings.Trim(v.Type, "!"), lit.literal, Names(v.Enum))
		}
	}
}
