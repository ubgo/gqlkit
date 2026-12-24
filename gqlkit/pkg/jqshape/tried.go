package jqshape

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/itchyny/gojq"
)

// What jq's functions, formats and operators take is asked of jq itself, not
// written down here: a call runs over values of each kind its input and its
// arguments may be, and one that fails over all of them fails at every run.
// The values are chosen so that a call that works for some value of a kind
// works for one of these (a text that is a number, a time, a list; a list
// that is a broken-down time): a missing one would refuse a call that works.

// texts, numbers, objects and lists are new values at each call: jq may
// write into what it is given.
func texts() []any {
	return []any{"a", "", "7", "true", "text", "[1]", "2015-03-05T23:51:47Z"}
}

func numbers() []any { return []any{1, 0, -1, 0.5, 2015} }

func bools() []any { return []any{true, false} }

func objects() []any {
	return []any{map[string]any{}, map[string]any{"a": 1}, map[string]any{"a": "a"}, map[string]any{"start": 0, "end": 1}, map[string]any{"a": map[string]any{"key": "a", "value": 1}}}
}

func lists() []any {
	return []any{
		[]any{}, []any{"a"}, []any{1}, []any{"a", 1}, []any{[]any{}}, []any{[]any{"a"}}, []any{map[string]any{}}, []any{map[string]any{"key": "a", "value": 1}},
		[]any{97}, []any{2015, 2, 5, 23, 51, 47, 4, 63},
	}
}

// anything is values of every kind.
func anything() []any {
	return slices.Concat([]any{nil}, texts(), numbers(), bools(), lists(), objects())
}

// operand is a part of a call to be tried: the values it may be, and a word
// that stands for them all, "" where none does (a long text).
type operand struct {
	kinds string
	may   []any
}

// anyOperand is an operand of every kind, and noOperand one that no call
// reads.
func anyOperand() operand { return operand{"any", anything()} }

// eachKind is an operand of every kind with few values: enough to say whose
// fault a failure is, that of the input or of the arguments.
func eachKind() operand {
	return operand{"each", []any{"a", "%Y", 1, 0, []any{"a"}, nil, true, map[string]any{}}}
}

func noOperand() operand { return operand{"none", []any{nil}} }

// operand is v as a part of a call.
func (v *Value) operand() operand {
	o := operand{may: v.may()}
	switch {
	case v.null():
		o.kinds = string(Null)
	case v.exact == nil:
		o.kinds = string(v.Kind) + "|" + strconv.FormatBool(v.Scalar) + strconv.FormatBool(v.MayNull)
	case len(v.exact) == 1:
		if text, err := gojq.Marshal(v.exact[0]); err == nil && len(text) <= maxWord {
			o.kinds = "= " + string(text)
		}
	}
	return o
}

// maxWord is the longest value an expression spells whose answers are kept.
const maxWord = 100

// may are values of each kind v may be, none for one that is not there.
func (v *Value) may() []any {
	var out []any
	switch {
	case v.fails != nil || v.Kind == None:
		return nil
	case v.null():
		return []any{nil}
	case v.exact != nil:
		return v.exact
	case v.Scalar:
		out = slices.Concat(texts(), numbers(), bools())
	case v.Kind == Unknown:
		return anything()
	case v.Kind == Object:
		out = objects()
	case v.Kind == List:
		out = lists()
	case v.Kind == Text:
		out = texts()
	case v.Kind == Number:
		out = numbers()
	case v.Kind == Bool:
		out = bools()
	}
	if v.MayNull {
		out = append(out, nil)
	}
	return out
}

// maxTries ends the reading of an expression that has jq asked too often, or
// that reads its own parts over and over: what is left of it is not known.
const maxTries = 20000

// spend takes one from what is left of the tries, and reports whether there
// was one.
func (c *check) spend() bool {
	if c.tries == nil {
		c.tries = new(int)
	}
	*c.tries++
	return *c.tries <= maxTries
}

// part is a check of one part of the expression, whose findings are c's only
// where it says so (took).
func (c *check) part() *check {
	c.spend()
	return &check{either: c.either, depth: c.depth, tries: c.tries, whole: c.whole}
}

// asked are the calls compiled so far, by their text: names of jq's own and
// the variables $a0, $a1... only.
var asked sync.Map // string to *gojq.Code, nil for one jq does not have

func compiled(call string) *gojq.Code {
	if code, ok := asked.Load(call); ok {
		return code.(*gojq.Code)
	}
	var code *gojq.Code
	if q, err := gojq.Parse(call); err == nil {
		code, _ = gojq.Compile(q, gojq.WithVariables([]string{"$a0", "$a1", "$a2"}))
	}
	asked.Store(call, code)
	return code
}

// failsAll reports whether a call of jq's own fails for every one of in with
// every choice of args ($a0, $a1...). A null that only gives null does not
// say that the call works: it reads nothing there. What jq does not have, or
// does not end, is not known to fail.
func (c *check) failsAll(call string, in operand, args ...operand) bool {
	key, told := call+"\x00"+in.kinds, in.kinds != ""
	for _, a := range args {
		key, told = key+"\x00"+a.kinds, told && a.kinds != ""
	}
	if !told {
		return c.tried(call, in.may, args)
	}
	if fails, ok := answered.Load(key); ok {
		return fails.(bool)
	}
	fails := c.tried(call, in.may, args)
	if *c.tries <= maxTries {
		answered.Store(key, fails)
	}
	return fails
}

// answered are the answers of failsAll, by call and what its parts are: the
// kinds are few, and so are the values a list's or a flag's jq spells.
var answered sync.Map // string to bool

func (c *check) tried(call string, in []any, args []operand) bool {
	code := compiled(call)
	if !c.spend() || code == nil || len(in) == 0 {
		return false
	}
	with := make([]any, 3) // every variable the code was compiled with
	var each func(i int) bool
	each = func(i int) bool {
		if i < len(args) {
			return len(args[i].may) > 0 && !slices.ContainsFunc(args[i].may, func(x any) bool {
				with[i] = x
				return !each(i + 1)
			})
		}
		return !slices.ContainsFunc(in, func(x any) bool {
			if !c.spend() {
				return true
			}
			got, failed, known := run(code, x, with...)
			nothing := !slices.ContainsFunc(got, func(r any) bool { return r != nil })
			return !failed && (!known || x != nil || !nothing)
		})
	}
	return each(0)
}

// exactly is v where the expression spells it: the one value it is.
func exactly(v *Value, x any) *Value {
	if small(x) {
		v.exact = []any{x}
	}
	return v
}

// maxExact is the longest text, and maxNumber the largest number, kept as the
// one value an expression spells: jq is asked about it before a run, and
// setpath([1e8]; 1) or jn(1e18; 1) would keep it busy.
const (
	maxExact  = 10_000
	maxNumber = 1_000_000
)

// small reports whether x is within those.
func small(x any) bool {
	switch x := x.(type) {
	case string:
		return len(x) <= maxExact
	case int:
		return -maxNumber <= x && x <= maxNumber
	case float64:
		return -maxNumber <= x && x <= maxNumber
	case []any:
		return !slices.ContainsFunc(x, func(x any) bool { return !small(x) })
	case map[string]any:
		for _, x := range x {
			if !small(x) {
				return false
			}
		}
		return true
	case bool, nil:
		return true
	}
	return false // a whole number past an int
}

// spelledNumber is a number as the expression writes it.
func spelledNumber(text string) any {
	if n, err := strconv.Atoi(text); err == nil {
		return n
	}
	f, _ := strconv.ParseFloat(text, 64)
	return f
}

// spells is the one value a list or an object made of nothing but literals
// is ([["a"]], {a: 1}).
func spells(t *gojq.Term) (v any, ok bool) {
	return spellsQuery(&gojq.Query{Term: t})
}

// spellsQuery is spells for a whole expression of one literal value.
func spellsQuery(q *gojq.Query) (v any, ok bool) {
	if !literalQuery(q) {
		return nil, false
	}
	code, err := gojq.Compile(q)
	if err != nil {
		return nil, false
	}
	got, failed, known := run(code, nil)
	if failed || !known || len(got) != 1 {
		return nil, false
	}
	return got[0], true
}

func literalQuery(q *gojq.Query) bool {
	switch {
	case q == nil:
		return true
	case len(q.FuncDefs) > 0:
		return false
	case q.Term != nil:
		return literalTerm(q.Term)
	}
	return q.Op == gojq.OpComma && literalQuery(q.Left) && literalQuery(q.Right)
}

func literalTerm(t *gojq.Term) bool {
	if len(t.SuffixList) > 0 {
		return false
	}
	switch t.Type {
	case gojq.TermTypeNull, gojq.TermTypeTrue, gojq.TermTypeFalse, gojq.TermTypeNumber:
		return true
	case gojq.TermTypeString:
		return len(t.Str.Queries) == 0
	case gojq.TermTypeUnary:
		return literalTerm(t.Unary.Term)
	case gojq.TermTypeQuery:
		return literalQuery(t.Query)
	case gojq.TermTypeArray:
		return literalQuery(t.Array.Query)
	case gojq.TermTypeObject:
		return !slices.ContainsFunc(t.Object.KeyVals, func(kv *gojq.ObjectKeyVal) bool {
			return kv.KeyQuery != nil || kv.Val == nil || strings.HasPrefix(kv.Key, "$") || kv.KeyString != nil && len(kv.KeyString.Queries) > 0 || !literalQuery(kv.Val)
		})
	}
	return false
}
