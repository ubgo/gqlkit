package jqshape

import (
	"cmp"
	"errors"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"

	"github.com/itchyny/gojq"
)

// The arguments of jq's functions. One no value can make right (a pattern
// that does not compile, startswith(1)) is the expression's fault, not the
// value's, and is known whatever it reads.

// patterns are the functions whose first argument is a regular expression,
// by their arguments, with the place of the flags (0: none).
var patterns = map[string]int{
	"test/1": 0, "test/2": 1, "match/1": 0, "match/2": 1, "capture/1": 0, "capture/2": 1, "scan/1": 0, "scan/2": 1,
	"splits/1": 0, "splits/2": 1, "split/2": 1, "sub/2": 0, "sub/3": 2, "gsub/2": 0, "gsub/3": 2,
}

// regexpFlags are the flags gojq takes in a pattern's flags.
const regexpFlags = "gim"

// closures are the arguments jq runs over values of its own, not over the
// function's input, by the functions that have them: an item, a match, what
// it gave before. Every other argument is a value.
var closures = map[string][]int{
	"IN/1": {0}, "IN/2": {0, 1}, "INDEX/1": {0}, "INDEX/2": {0, 1}, "JOIN/2": {1}, "JOIN/3": {1, 2}, "JOIN/4": {1, 2, 3},
	"add/1": {0}, "all/1": {0}, "all/2": {0, 1}, "any/1": {0}, "any/2": {0, 1}, "del/1": {0}, "first/1": {0}, "fromstream/1": {0},
	"group_by/1": {0}, "gsub/2": {1}, "gsub/3": {1}, "isempty/1": {0}, "last/1": {0}, "limit/2": {1}, "map/1": {0}, "map_values/1": {0},
	"max_by/1": {0}, "min_by/1": {0}, "nth/2": {1}, "path/1": {0}, "paths/1": {0}, "pick/1": {0}, "recurse/1": {0}, "recurse/2": {0, 1},
	"repeat/1": {0}, "select/1": {0}, "skip/2": {1}, "sort_by/1": {0}, "sub/2": {1}, "sub/3": {1}, "truncate_stream/1": {0}, "unique_by/1": {0},
	"until/2": {0, 1}, "walk/1": {0}, "while/2": {0, 1}, "with_entries/1": {0},
}

// paths are the functions that read a closure as a path: a value equal to
// the input is one ("b" | path("b")).
var paths = words("path pick del")

// untried are the functions jq is not asked about: they raise an error or
// end the run as they are meant to, read what is not there before a run, or
// may make a list of any length (combinations).
var untried = words("error/0 error/1 halt/0 halt_error/0 halt_error/1 input/0 inputs/0 debug/1 env/0 modulemeta/0 combinations/1")

// tries are what a call is tried with in a closure's place: a call that
// fails with each fails before it comes to run the closure.
var tries = []string{"empty", ".", "1", `"a"`, "true"}

// arguments are the values of a call's arguments over in, nil in a
// closure's place. A closure of literals alone (first(1)) is a value too: it
// gives the same over whatever it runs.
func (c *check) arguments(f *gojq.Func, in *Value, s scope) []*Value {
	args := make([]*Value, len(f.Args))
	own := closures[f.Name+"/"+strconv.Itoa(len(f.Args))]
	for i, a := range f.Args {
		if !slices.Contains(own, i) || literalQuery(a) && !paths[f.Name] {
			args[i] = c.gathered(a, in, s)
		}
	}
	return args
}

// orValue is what v may be and x too: a path that is a value is one where the
// input is that very value.
func (v *Value) orValue(x any) *Value {
	k := kindOf(x)
	plain := k != List && k != Object
	if v.null() || v.exact != nil || k != v.Kind && (v.Kind != Unknown || v.Scalar && !plain) {
		return v
	}
	either := *v
	either.exact = append(slices.Clone(v.may()), x)
	return &either
}

// kindOf is the kind of a value in hand.
func kindOf(x any) Kind {
	switch x.(type) {
	case nil:
		return Null
	case bool:
		return Bool
	case string:
		return Text
	case []any:
		return List
	case map[string]any:
		return Object
	}
	return Number
}

// gives reports whether q gives a value whatever it reads, if it does not
// fail: a path of names, a literal, an object or a list.
func gives(q *gojq.Query) bool {
	switch {
	case q == nil || len(q.FuncDefs) > 0:
		return false
	case q.Term == nil:
		return q.Op == gojq.OpPipe && len(q.Patterns) == 0 && gives(q.Left) && gives(q.Right)
	case slices.ContainsFunc(q.Term.SuffixList, func(s *gojq.Suffix) bool { return s.Iter || s.Optional || s.Index != nil && s.Index.Name == "" }):
		return false
	}
	switch q.Term.Type {
	case gojq.TermTypeIdentity, gojq.TermTypeNull, gojq.TermTypeTrue, gojq.TermTypeFalse, gojq.TermTypeNumber, gojq.TermTypeArray:
		return true
	case gojq.TermTypeIndex:
		return q.Term.Index.Name != ""
	case gojq.TermTypeString:
		return len(q.Term.Str.Queries) == 0
	case gojq.TermTypeQuery:
		return gives(q.Term.Query)
	}
	return false
}

// asking is a call of jq's own function as jq is asked about it.
type asking struct {
	c *check
	// calls are the texts of the call, one for each stand-in of a closure,
	// with $a0, $a1 where an argument is a value.
	calls []string
	// in is the input, with the arguments as they are, and every the same
	// arguments of any kind.
	in          *Value
	with, every []operand
	// noPath: a value stands where the function reads a path.
	noPath bool
}

// ask is the call of f over in with those arguments.
func (c *check) ask(f *gojq.Func, in *Value, args []*Value) *asking {
	a := &asking{c: c, in: in}
	own, standIns := closures[f.Name+"/"+strconv.Itoa(len(args))], tries
	if paths[f.Name] {
		if x, spelled := spellsQuery(f.Args[0]); spelled {
			a.noPath, a.in, standIns = true, in.orValue(x), []string{f.Args[0].String()}
		}
	}
	if len(own) == 0 {
		standIns = []string{""}
	}
	for _, standIn := range standIns {
		if standIn == "empty" && slices.ContainsFunc(own, func(i int) bool { return gives(f.Args[i]) }) {
			continue
		}
		parts := make([]string, len(args))
		for i, arg := range args {
			if parts[i] = "$a" + strconv.Itoa(i); arg == nil {
				parts[i] = standIn
			}
		}
		call := f.Name
		if len(args) > 0 {
			call += "(" + strings.Join(parts, "; ") + ")"
		}
		a.calls = append(a.calls, call)
	}
	for _, arg := range args {
		if arg == nil {
			a.with, a.every = append(a.with, noOperand()), append(a.every, noOperand())
			continue
		}
		a.with, a.every = append(a.with, arg.operand()), append(a.every, eachKind())
	}
	return a
}

// fails reports whether jq fails over all of in with all of the arguments.
func (a *asking) fails(in operand, args []operand) bool {
	return !slices.ContainsFunc(a.calls, func(call string) bool { return !a.c.failsAll(call, in, args...) })
}

// refuses is the failure of a call of jq's own f that works for no value in
// may be with its arguments, or nil.
func (c *check) refuses(f *gojq.Func, in *Value, args []*Value) *Value {
	name := f.Name + "/" + strconv.Itoa(len(args))
	if in.fails != nil || in.Kind == None || untried[name] {
		return nil
	}
	if at, is := patterns[name]; is {
		flags := &Value{Kind: Null, exact: []any{nil}}
		if at > 0 {
			flags = args[at]
		}
		if why, words := wrongPattern(f.Name, args[0], flags); why != "" {
			return c.wrongly(why, words)
		}
	}
	if f.Name == "strptime" && args[0].Kind == Text && (in.Kind == Text || in.Kind == Unknown) {
		return nil // only a time of its format tells
	}
	a := c.ask(f, in, args)
	if !in.null() && !a.fails(a.in.operand(), a.with) {
		return nil
	}
	return c.blame(a, f, args)
}

// blame says why a call that fails does: for its arguments, whatever they
// are given, for its input, or for the two together. A null input is run for
// real (overNull), so only the arguments are blamed there.
func (c *check) blame(a *asking, f *gojq.Func, args []*Value) *Value {
	values := slices.DeleteFunc(slices.Clone(args), func(v *Value) bool { return v == nil })
	in := a.in
	switch {
	case a.noPath:
		why := f.Name + " takes a path, such as .name, not a value"
		return c.fail(why, "%s: %s", why, f.Args[0])
	case len(values) > 0 && a.fails(anyOperand(), a.with):
		why, words := wrongArguments(f.Name, values)
		if !slices.ContainsFunc(values, func(v *Value) bool { return v.exact == nil }) {
			return c.wrongly(why, words)
		}
		return c.fail(why, "%s", why)
	case in.null():
		return nil
	}
	kind := *in
	kind.exact = nil
	switch {
	case a.fails(kind.operand(), a.every):
		return c.fail(f.Name+" does not take "+in.kindName(), "%s, which %s does not take", in.What(), f.Name)
	case in.exact != nil && a.fails(in.operand(), a.every):
		return c.fail(f.Name+" does not take the "+strings.TrimPrefix(in.kindName(), "a ")+" it is given", "%s does not take %s", f.Name, in.said())
	}
	why := f.Name + " does not take " + in.kindName() + " with " + argumentKinds(values)
	return c.fail(why, "%s: %s", why, in.What())
}

// wrongly is the failure of a call whose arguments the expression spells and
// no value can make right, with those words.
func (c *check) wrongly(why, words string) *Value {
	v := c.fail(why, "%s: %s", why, words)
	c.wrong = cmp.Or(c.wrong, v.fails)
	return v
}

// wrongArguments says that a function refuses its arguments over any value,
// and with which words of the expression, where it spells them.
func wrongArguments(name string, args []*Value) (why, words string) {
	var said []string
	for _, a := range args {
		said = append(said, a.said())
	}
	arguments := map[bool]string{true: "argument", false: "arguments"}[len(args) == 1]
	return name + " does not take its " + arguments + " (" + argumentKinds(args) + ")", strings.Join(said, "; ")
}

// argumentKinds are the kinds of a call's values, for a message.
func argumentKinds(args []*Value) string {
	var kinds []string
	for _, a := range args {
		kinds = append(kinds, cmp.Or(a.kindName(), "any value"))
	}
	return strings.Join(kinds, "; ")
}

// wrongPattern says why a function's pattern or its flags can never work,
// and with which of the expression's words; "" when nothing says so.
func wrongPattern(name string, pattern, flags *Value) (why, words string) {
	text, spelled := spelledText(pattern)
	set, given := spelledText(flags)
	switch {
	case pattern.exact != nil && !spelled:
		return "the pattern of " + name + " is " + string(pattern.Kind) + ", not text", pattern.said()
	case flags.exact != nil && !given && flags.Kind != Null:
		return "the flags of " + name + " are " + string(flags.Kind) + ", not text", flags.said()
	case strings.Trim(set, regexpFlags) != "":
		return "the flags of " + name + " are not of g, i and m", flags.said()
	case !spelled:
		return "", ""
	}
	if _, err := regexp.Compile(text); err != nil {
		why = "the pattern of " + name + " is not a regular expression"
		// The code is Go's own word for the fault; the rest of its error
		// quotes the pattern.
		if at := (*syntax.Error)(nil); errors.As(err, &at) {
			why += ": " + string(at.Code)
		}
		return why, pattern.said()
	}
	return "", ""
}

// spelledText is the text a value is, where the expression spells it.
func spelledText(v *Value) (text string, ok bool) {
	if v.exact != nil {
		text, ok = v.exact[0].(string)
	}
	return text, ok
}
