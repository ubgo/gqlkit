package jqshape

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/itchyny/gojq"
)

// scope is what a name in the expression stands for: its $variables and
// the functions it defines.
type scope struct {
	vars  map[string]*Value
	funcs map[string]*function
}

// function is a function of the expression's own, or an argument of one:
// its body, read where it was written.
type function struct {
	body *gojq.Query
	args []string
	in   scope
}

// let is the scope with $name bound to v.
func (s scope) let(name string, v *Value) scope {
	s.vars = maps.Clone(s.vars)
	if s.vars == nil {
		s.vars = map[string]*Value{}
	}
	s.vars[name] = v
	return s
}

// with is the scope with a function of that name and number of arguments.
func (s scope) with(name string, f *function) scope {
	s.funcs = maps.Clone(s.funcs)
	if s.funcs == nil {
		s.funcs = map[string]*function{}
	}
	s.funcs[name+"/"+strconv.Itoa(len(f.args))] = f
	return s
}

// def is the scope with a function of the expression's own, which its own
// body may call.
func (s scope) def(d *gojq.FuncDef) scope {
	f := &function{body: d.Body, args: d.Args}
	f.in = s.with(d.Name, f)
	return f.in
}

// bind is the scope inside `left as <patterns> | ...`, and the failure of
// taking left apart ({name: $n}, [$a]). One of several patterns (`?//`) is
// tried where another fails, so their names stay unknown.
func (c *check) bind(patterns []*gojq.Pattern, left, in *Value, s scope) (scope, *Value) {
	if len(patterns) != 1 {
		return s, Any
	}
	p := patterns[0]
	if p.Name != "" {
		return s.let(p.Name, left), Any
	}
	failed := Any
	take := func(v *Value, inner *gojq.Pattern) {
		if failed = firstFailed(failed, v); inner != nil {
			var why *Value
			s, why = c.bind([]*gojq.Pattern{inner}, v, in, s)
			failed = firstFailed(failed, why)
		}
	}
	for _, x := range p.Array {
		take(c.index(&gojq.Index{Start: &gojq.Query{Term: &gojq.Term{Type: gojq.TermTypeNumber, Number: "0"}}}, left, in, s), x)
	}
	for _, x := range p.Object {
		switch {
		case strings.HasPrefix(x.Key, "$"):
			v := c.field(left, x.Key[1:])
			s = s.let(x.Key, v)
			take(v, x.Val)
		case x.Key != "":
			take(c.field(left, x.Key), x.Val)
		default:
			take(c.index(&gojq.Index{Str: x.KeyString, Start: x.KeyQuery}, left, in, s), x.Val)
		}
	}
	return s, failed
}

// variable is the value of a $name; unknown for one bound elsewhere (a
// list value, $ENV).
func (s scope) variable(name string) *Value {
	if v := s.vars[name]; v != nil {
		return v
	}
	return Any
}

// results are the kinds of what jq's functions give whose arguments read
// the same value as the function; any other function's arguments are not
// read.
var results = map[string]Kind{
	"not": Bool, "type": Text, "length": Number, "utf8bytelength": Number,
	"tostring": Text, "tojson": Text, "ascii_downcase": Text, "ascii_upcase": Text,
	"join": Text, "ltrimstr": Text, "rtrimstr": Text, "trim": Text, "sub": Text, "gsub": Text,
	"tonumber": Number, "floor": Number, "ceil": Number, "round": Number,
	"startswith": Bool, "endswith": Bool, "test": Bool, "contains": Bool, "inside": Bool,
	"split": Unknown, "index": Unknown, "rindex": Unknown, "indices": Unknown, "match": Unknown, "capture": Unknown,
	"del": Unknown, "path": Unknown, "add": Unknown, "fromjson": Unknown,
	"empty": None,
}

// byKind are the functions that take or refuse a value by its kind alone,
// so one value of the kind tells (refuses). Of a text, tonumber and
// fromjson ask more.
var byKind = words(`length utf8bytelength ascii_downcase ascii_upcase explode trim ltrim rtrim ltrimstr rtrimstr startswith endswith
	test match capture scan split splits sub gsub join keys keys_unsorted to_entries has contains add any all flatten
	floor ceil round sqrt abs sort unique reverse min max first last tonumber fromjson
	map sort_by unique_by min_by max_by group_by with_entries`)

// listsOnly are those that take a list whatever their argument reads.
var listsOnly = words("map sort_by unique_by min_by max_by group_by with_entries")

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// maxDepth ends the reading of a function that calls itself.
const maxDepth = 5

// call is a function call.
func (c *check) call(f *gojq.Func, in *Value, s scope) *Value {
	if strings.HasPrefix(f.Name, "$") {
		return s.variable(f.Name)
	}
	if own := s.funcs[f.Name+"/"+strconv.Itoa(len(f.Args))]; own != nil {
		return c.own(own, f.Args, in, s)
	}
	if v := cmp.Or(c.wrongArgument(f, in, s), c.refuses(f, in)); v != nil {
		return v
	}
	arg := func(i int, over *Value) *Value { return c.query(f.Args[i], over, s) }
	switch n := len(f.Args); f.Name {
	case "select":
		return selected(in, arg(0, in))
	case "first", "last":
		if n == 0 {
			return c.first(in)
		}
		return c.firstOf(f.Args[0], in, s)
	case "limit":
		return firstFailed(arg(0, in), c.firstOf(f.Args[1], in, s))
	case "has":
		k := arg(0, in)
		if k.Kind == Text && k.literal != "" && in.Kind == Object {
			name, _ := strconv.Unquote(k.literal)
			c.field(in, name)
		}
		return firstFailed(k, &Value{Kind: Bool})
	case "IN":
		over := in
		if n == 2 {
			over = c.firstOf(f.Args[0], in, s)
		}
		c.each(f.Args[n-1], func(q *gojq.Query) { c.compare(over, c.query(q, in, s)) })
		return firstFailed(over, &Value{Kind: Bool})
	case "isempty":
		arg(0, in) // one that fails after a first value is not empty
		return &Value{Kind: Bool}
	case "error":
		for i := range f.Args {
			arg(i, in)
		}
		return &Value{fails: &Reason{Full: "it raises an error", Plain: "it raises an error"}}
	}
	if v := c.itemsCall(f, in, s); v != nil {
		return v
	}
	kind, ok := results[f.Name]
	if !ok {
		return Any
	}
	for i := range f.Args {
		if v := c.gathered(f.Args[i], in, s); v.fails != nil {
			return v
		}
	}
	return &Value{Kind: kind}
}

// selected is what select(is) gives of in.
func selected(in, is *Value) *Value {
	switch {
	case is.fails != nil || is.absent != nil:
		return is
	case is.null() || is.Kind == None || is.literal == "false":
		return &Value{Kind: None}
	}
	return in
}

// own reads the body of a function of the expression's own over in.
func (c *check) own(f *function, args []*gojq.Query, in *Value, s scope) *Value {
	if c.depth >= maxDepth {
		return Any
	}
	c.depth++
	defer func() { c.depth-- }()
	inner := f.in
	for i, name := range f.args {
		if strings.HasPrefix(name, "$") {
			v := c.query(args[i], in, s)
			if v.fails != nil {
				return v
			}
			inner, name = inner.let(name, v), name[1:]
		}
		inner = inner.with(name, &function{body: args[i], in: s})
	}
	return c.query(f.body, in, inner)
}

// itemsCall is a call of a function that reads each item of a list, or nil
// for any other. One that fails over each item fails over the list.
func (c *check) itemsCall(f *gojq.Func, in *Value, s scope) *Value {
	arg := func(i int, over *Value) *Value { return c.query(f.Args[i], over, s) }
	switch f.Name {
	case "map":
		each := arg(0, c.items(in))
		return firstFailed(each, &Value{Kind: List, Elem: each})
	case "any", "all":
		is := &Value{Kind: Bool}
		if in.Kind == Object {
			return is // one of its values may decide
		}
		switch len(f.Args) {
		case 0:
			is = firstFailed(c.items(in), is)
		case 1:
			is = firstFailed(arg(0, c.items(in)), is)
		case 2:
			is = firstFailed(arg(1, arg(0, in)), is)
		}
		return is
	case "sort", "reverse", "unique":
		return in
	case "min", "max":
		return c.items(in)
	case "sort_by", "unique_by", "min_by", "max_by", "group_by":
		item := c.items(in)
		if by := arg(0, item); by.fails != nil {
			return by
		}
		switch f.Name {
		case "min_by", "max_by":
			return item
		case "group_by":
			return &Value{Kind: List, Elem: &Value{Kind: List, Elem: item}}
		}
		return in
	}
	return nil
}

// each calls do on the parts of `a, b, c`.
func (c *check) each(q *gojq.Query, do func(*gojq.Query)) {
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

// samples are a value of each kind in may be, nil when that is not known.
func samples(in *Value) []any {
	switch {
	case in.fails != nil || in.null():
	case in.Scalar:
		return []any{"a", 1, true}
	case in.Kind == Object:
		return []any{map[string]any{}}
	case in.Kind == List:
		return []any{[]any{}}
	case in.Kind == Text:
		return []any{"a"}
	case in.Kind == Number:
		return []any{1}
	case in.Kind == Bool:
		return []any{true}
	}
	return nil
}

// refuses is the failure of a function that takes no value of in's kind,
// or nil. Its arguments must be spelled, not read, to be asked here, but
// for one that sorts or maps by them (listsOnly).
func (c *check) refuses(f *gojq.Func, in *Value) *Value {
	over := samples(in)
	if !byKind[f.Name] || len(over) == 0 {
		return nil
	}
	ask := *f
	if listsOnly[f.Name] {
		ask.Args = []*gojq.Query{{Term: &gojq.Term{Type: gojq.TermTypeIdentity}}}
	}
	for _, a := range f.Args {
		if !listsOnly[f.Name] && (a.Term == nil || len(a.Term.SuffixList) > 0 || a.Term.Type != gojq.TermTypeNumber && (a.Term.Type != gojq.TermTypeString || len(a.Term.Str.Queries) > 0)) {
			return nil
		}
	}
	code, err := gojq.Compile(&gojq.Query{Term: &gojq.Term{Type: gojq.TermTypeFunc, Func: &ask}})
	if err != nil {
		return nil
	}
	for _, x := range over {
		_, text := x.(string)
		if text && (f.Name == "tonumber" || f.Name == "fromjson") {
			return nil
		}
		if _, failed, _ := run(code, x); !failed {
			return nil
		}
	}
	return c.fail(f.Name+" does not take "+in.kindName(), "%s, which %s does not take", in.What(), f.Name)
}

// maxResults and maxRun end the run of an expression that would not end.
const (
	maxResults = 100
	maxRun     = 100 * time.Millisecond
)

// run runs compiled jq over a value; known is false when it did not end.
func run(code *gojq.Code, v any) (out []any, failed, known bool) {
	ctx, cancel := context.WithTimeout(context.Background(), maxRun)
	defer cancel()
	iter := code.RunWithContext(ctx, v)
	for len(out) < maxResults {
		r, more := iter.Next()
		if !more {
			return out, false, true
		}
		if err, isErr := r.(error); isErr {
			var halt *gojq.HaltError
			switch {
			case ctx.Err() != nil:
				return nil, false, false
			case errors.As(err, &halt) && halt.Value() == nil:
				return out, false, true
			}
			return nil, true, true
		}
		out = append(out, r)
	}
	return nil, false, false
}

// overNull is what q makes of in, which is null at every run: jq itself
// says. out is what the reading made of it, for a part that needs what is
// around it (a $variable, a function defined before it).
func overNull(q *gojq.Query, in, out *Value) *Value {
	code, err := gojq.Compile(q)
	if err != nil {
		return out
	}
	got, failed, known := run(code, nil)
	switch {
	case !known:
		return Any
	case failed:
		return overAbsent(in)
	case len(got) == 0:
		return &Value{Kind: None}
	}
	for _, x := range got {
		if x != nil {
			if out.fails != nil || out.absent != nil {
				return Any
			}
			return out
		}
	}
	return in
}
