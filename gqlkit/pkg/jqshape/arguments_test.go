package jqshape

import (
	"strings"
	"testing"

	"github.com/itchyny/gojq"
)

// TestAWrongArgumentIsNotTheValues (class guard; J23 of blind test 8): every
// function of jq whose error can come from its argument × a right and wrong
// ones × every shape of an answer. A wrong argument is said of the
// expression, whatever it reads and also where a run may never come to it;
// a right one is never blamed, and jq itself says which is which.
func TestAWrongArgumentIsNotTheValues(t *testing.T) {
	calls := map[string][]string{
		"startswith": {`"a"`, `1`, `null`, `true`}, "endswith": {`"a"`, `1`}, "split": {`"a"`, `1`, `"a"; "g"`, `"a"; null`, `"("; "g"`, `"a"; "z"`},
		"has": {`"a"`, `0`, `true`, `null`}, "flatten": {`1`, `-1`, `"a"`}, "getpath": {`["a"]`, `1`, `"a"`}, "strftime": {`"%Y"`, `1`}, "strptime": {`1`},
		"range": {`3`, `"a"`}, "ltrimstr": {`"a"`, `1`}, "join": {`","`, `1`}, "contains": {`"a"`, `1`, `null`}, "delpaths": {`[["a"]]`, `1`}, "nth": {`0`, `"a"`},
	}
	for name, args := range map[string]string{"test": "P", "match": "P", "capture": "P", "scan": "P", "splits": "P", "sub": `P; "x"`, "gsub": `P; "x"`} {
		for _, p := range []string{`"a"`, `"(?<n>a)"`, `"\\d"`, `"("`, `"["`, `"\\"`, `1`, `null`, `"a(?=b)"`} {
			with := strings.ReplaceAll(args, "P", p)
			calls[name] = append(calls[name], with, with+`; "gi"`, with+`; "z"`, with+`; 1`)
		}
	}
	blames := func(why *Reason) bool {
		return why != nil && (strings.HasPrefix(why.Plain, "the pattern of ") || strings.HasPrefix(why.Plain, "the flags of ") || strings.Contains(why.Plain, "does not take its argument"))
	}
	everyValue := anything()
	for _, sh := range shapes {
		everyValue = append(everyValue, sh.of...)
	}
	wrongs, rights := 0, 0
	for name, all := range calls {
		for _, args := range all {
			text := name + "(" + args + ")"
			q, err := gojq.Parse(text)
			if err != nil {
				t.Fatal(text, err)
			}
			code, err := gojq.Compile(q)
			if err != nil {
				t.Fatal(text, err)
			}
			wrong, _ := outcome(code, everyValue)
			if wrong {
				wrongs++
			} else {
				rights++
			}
			for _, sh := range append(shapes, shape{"not known", func(string) *Value { return Any }, nil}) {
				for form, said := range map[string]bool{"X": true, ".[] | select(X)": true, "[.[] | X]": true, "X // 1": true, "if . then X else 1 end": true, `(X)?`: false, "try X catch 1": false, "[.[] | X?]": false} {
					in := sh.v("a row")
					if strings.Contains(form, ".[]") && (in.Scalar || in.Kind != List && in.Kind != Unknown) {
						continue // the items fail first
					}
					_, why, _ := Reads(strings.ReplaceAll(form, "X", text), in)
					if got := blames(why); got != (wrong && said) {
						t.Errorf("%s over %s, as %s: blamed %v, want %v: %+v", text, sh.name, form, got, wrong && said, why)
					}
					if why != nil && strings.ContainsAny(why.Plain, `"\[`) {
						t.Errorf("%s: the plain reason repeats the expression: %s", text, why.Plain)
					}
				}
			}
		}
	}
	if wrongs < 200 || rights < 50 {
		t.Errorf("%d wrong arguments and %d right ones: the walk is empty", wrongs, rights)
	}
	// By a $variable and in a function of the expression's own.
	for _, text := range []string{`"(" as $p | test($p)`, `def f($p): test($p); f("(")`, `def f: test("("); f`, `(("(")) as $p | sub($p; .x)`} {
		if _, why, _ := Reads(text, Any); !blames(why) {
			t.Errorf("%s: not refused", text)
		}
	}
	for _, text := range []string{`def test(p): 1; test("(")`, `test(.p)`, `"(" as $p | . as {p: $p} | test($p)`} {
		if _, why, _ := Reads(text, Any); why != nil {
			t.Errorf("%s: refused (%s)", text, why.Full)
		}
	}
}
