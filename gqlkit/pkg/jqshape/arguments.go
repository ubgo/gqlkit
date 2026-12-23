package jqshape

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/itchyny/gojq"
)

// The arguments an expression spells for jq's functions: one no value can
// make right (a pattern that does not compile, startswith(1)) is the
// expression's fault, not the value's, and is known whatever it reads.

// patterns are the functions whose first argument is a regular expression,
// by their arguments, with the place of the flags (0: none).
var patterns = map[string]int{
	"test/1": 0, "test/2": 1, "match/1": 0, "match/2": 1, "capture/1": 0, "capture/2": 1, "scan/1": 0, "scan/2": 1,
	"splits/1": 0, "splits/2": 1, "split/2": 1, "sub/2": 0, "sub/3": 2, "gsub/2": 0, "gsub/3": 2,
}

// argued are the other functions that refuse some arguments over every
// value, so a value of each kind tells (anyKind).
var argued = words("startswith endswith split join has contains inside flatten nth range getpath delpaths strftime strflocaltime strptime implode ltrimstr rtrimstr trimstr")

// regexpFlags are the flags gojq takes in a pattern's flags.
const regexpFlags = "gim"

// anyKind are values of every kind jq has, and those strptime asks for.
func anyKind() []any {
	return []any{nil, true, 1, "a", map[string]any{}, map[string]any{"a": 1}, []any{}, []any{"a"}, []any{1}, []any{2015, 2, 5, 23, 51, 47, 4, 63}}
}

// wrongArgument is the failure of a call of jq's own f with an argument
// that is wrong over every value, or nil.
func (c *check) wrongArgument(f *gojq.Func, in *Value, s scope) *Value {
	if in.fails != nil || in.Kind == None || len(f.Args) == 0 {
		return nil
	}
	args := make([]*Value, len(f.Args))
	for i, a := range f.Args {
		args[i] = (&check{either: true, depth: c.depth}).query(a, in, s)
	}
	why, full := "", ""
	if at, is := patterns[f.Name+"/"+strconv.Itoa(len(args))]; is {
		flags := &Value{Kind: Null, literal: "null"}
		if at > 0 {
			flags = args[at]
		}
		why, full = wrongPattern(f.Name, args[0], flags)
	} else if argued[f.Name] {
		why, full = wrongForAll(f.Name, args)
	}
	if why == "" {
		return nil
	}
	v := c.fail(why, "%s", why+": "+full)
	c.wrong = cmp.Or(c.wrong, v.fails)
	return v
}

// wrongPattern says why a function's pattern or its flags can never work,
// and with which of the expression's words; "" when nothing says so.
func wrongPattern(name string, pattern, flags *Value) (why, full string) {
	switch {
	case pattern.literal != "" && pattern.Kind != Text:
		return "the pattern of " + name + " is " + string(pattern.Kind) + ", not text", pattern.literal
	case flags.literal != "" && flags.Kind != Text && flags.Kind != Null:
		return "the flags of " + name + " are " + string(flags.Kind) + ", not text", flags.literal
	case flags.Kind == Text && flags.literal != "" && strings.Trim(spelled(flags), regexpFlags) != "":
		return "the flags of " + name + " are not of g, i and m", flags.literal
	case pattern.literal == "":
		return "", ""
	}
	if failed, known := failsOver("test", []*Value{pattern}, "a"); failed && known {
		return "the pattern of " + name + " is not a regular expression", pattern.literal
	}
	return "", ""
}

// wrongForAll says that a function refuses its arguments, all of them
// spelled, over a value of every kind.
func wrongForAll(name string, args []*Value) (why, full string) {
	kinds, texts := make([]string, len(args)), make([]string, len(args))
	for i, a := range args {
		if a.literal == "" {
			return "", ""
		}
		kinds[i], texts[i] = string(a.Kind), a.literal
	}
	if name == "strptime" && args[0].Kind == Text {
		return "", "" // only a time of its format tells
	}
	for _, v := range anyKind() {
		if failed, known := failsOver(name, args, v); !failed || !known {
			return "", ""
		}
	}
	return name + " does not take its argument (" + strings.Join(kinds, "; ") + ")", strings.Join(texts, "; ")
}

// failsOver runs a function with the arguments the expression spells over v.
func failsOver(name string, args []*Value, v any) (failed, known bool) {
	texts := make([]string, len(args))
	for i, a := range args {
		texts[i] = a.literal
		if a.Kind == Text {
			b, _ := json.Marshal(spelled(a)) // jq's quotes are JSON's, not Go's
			texts[i] = string(b)
		}
	}
	q, err := gojq.Parse(name + "(" + strings.Join(texts, "; ") + ")")
	if err != nil {
		return false, false
	}
	code, err := gojq.Compile(q)
	if err != nil {
		return false, false
	}
	_, failed, known = run(code, v)
	return failed, known
}

// spelled is the text the expression spells for v.
func spelled(v *Value) string {
	text, _ := strconv.Unquote(v.literal)
	return text
}
