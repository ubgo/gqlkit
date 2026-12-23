package output

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Numbers in a template. The answer says 3 for a Float as it says 3.5, and
// a template must do the same with both: `printf "%.2f"`, `gt .cpu 1.0`,
// `gt .cpu 1`. So a number prints under every verb by what it is worth,
// and compares with any other number (templateCompare), whatever Go type
// holds it. The Go kind stays a number's, for what a template asks of it:
// an int to index and to range over, zero is false in an if.
//
// whole is a whole number, decimal another one a float64 holds exactly
// enough to print the server's digits, and exact one that neither holds.
type (
	whole   int
	decimal float64
	exact   struct {
		text string
		rat  *big.Rat
	}
)

// number is one of the three.
type number interface {
	fmt.Formatter
	// worth is the number's exact value, nil for an infinity or NaN.
	worth() *big.Rat
}

func (n whole) worth() *big.Rat   { return new(big.Rat).SetInt64(int64(n)) }
func (d decimal) worth() *big.Rat { return ratOf(strconv.FormatFloat(float64(d), 'g', -1, 64)) }
func (e exact) worth() *big.Rat   { return e.rat }

// Format prints the number under a verb.
func (n whole) Format(w fmt.State, verb rune) { formatNumber(w, verb, strconv.Itoa(int(n)), int(n), n) }

// Format prints the number under a verb: in plain digits where none asks
// for another form.
func (d decimal) Format(w fmt.State, verb rune) {
	formatNumber(w, verb, strconv.FormatFloat(float64(d), 'f', -1, 64), float64(d), d)
}

// Format prints the number under a verb.
func (e exact) Format(w fmt.State, verb rune) { formatNumber(w, verb, e.text, floatOf(e.rat), e) }

// formatNumber prints n, whose plain digits are text and whose Go value is
// native.
func formatNumber(w fmt.State, verb rune, text string, native any, n number) {
	as := fmt.FormatString(w, verb)
	worth := n.worth()
	switch {
	case worth == nil:
	case verb == 'v' || verb == 's':
		native, as = text, fmt.FormatString(w, 's')
	case strings.ContainsRune("eEfFgG", verb):
		native = floatOf(worth)
	case strings.ContainsRune("dbcoOqxXU", verb) && worth.IsInt():
		native = worth.Num()
		if worth.Num().IsInt64() {
			native = worth.Num().Int64()
		}
	case verb == 'd':
		// A whole number was expected and the answer has another: its
		// digits, not Go's %!d(...).
		native, as = text, fmt.FormatString(w, 's')
	}
	_, _ = fmt.Fprintf(w, as, native)
}

// floatOf is a number as the e, f and g verbs take it: a float64 where that
// is the number the server wrote, else as many digits as it has.
func floatOf(r *big.Rat) any {
	if f, ok := exactly(r); ok {
		return f
	}
	return new(big.Float).SetPrec(uint(r.Num().BitLen() + r.Denom().BitLen() + 64)).SetRat(r)
}

func ratOf(text string) *big.Rat {
	if r, ok := new(big.Rat).SetString(text); ok {
		return r
	}
	return nil
}

// exactly is the float64 that prints r's own digits; ok is false where none
// does.
func exactly(r *big.Rat) (f float64, ok bool) {
	f, _ = r.Float64()
	same := ratOf(strconv.FormatFloat(f, 'g', -1, 64))
	return f, same != nil && same.Cmp(r) == 0
}

// maxExponent is the largest power of ten a number is worked out with: a
// longer one ("1e999999999") would take all memory to write in full.
const maxExponent = 1000

// templateValue makes the numbers of a value a template's, in place.
func templateValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			t[k] = templateValue(x)
		}
	case []any:
		for i, x := range t {
			t[i] = templateValue(x)
		}
	case json.Number:
		return numberOf(t.String())
	case int:
		return whole(t)
	case *big.Int:
		return numberOf(t.String())
	case float64:
		if math.IsInf(t, 0) || math.IsNaN(t) {
			return decimal(t)
		}
		return numberOf(strconv.FormatFloat(t, 'g', -1, 64))
	}
	return v
}

// numberOf is the template's number of a JSON number's text.
func numberOf(text string) any {
	if i, err := strconv.Atoi(text); err == nil {
		return whole(i)
	}
	if _, exp, ok := strings.Cut(strings.ToLower(text), "e"); ok {
		if n, err := strconv.Atoi(exp); err != nil || n > maxExponent || n < -maxExponent {
			return text
		}
	}
	r := ratOf(text)
	if r == nil {
		return text
	}
	if r.IsInt() && r.Num().IsInt64() && math.Abs(float64(r.Num().Int64())) <= math.MaxInt32 {
		return whole(r.Num().Int64()) // 3.0 and 1e3; an int has 32 bits on some machines
	}
	if f, ok := exactly(r); ok {
		return decimal(f)
	}
	if r.IsInt() {
		text = r.Num().String()
	}
	return exact{text: text, rat: r}
}

// worthOf is the exact value of an argument of a template's comparison: a
// number of the answer, or one the template spells or works out (len).
func worthOf(v any) *big.Rat {
	switch t := v.(type) {
	case number:
		return t.worth()
	case int:
		return new(big.Rat).SetInt64(int64(t))
	case float64:
		return ratOf(strconv.FormatFloat(t, 'g', -1, 64))
	}
	return nil
}

// templateCompare are text/template's comparisons for two numbers, by how
// the first stands to the second. The built-in ones refuse an int beside a
// float.
var templateCompare = map[string]func(cmp int) bool{
	"eq": func(c int) bool { return c == 0 }, "ne": func(c int) bool { return c != 0 },
	"lt": func(c int) bool { return c < 0 }, "le": func(c int) bool { return c <= 0 },
	"gt": func(c int) bool { return c > 0 }, "ge": func(c int) bool { return c >= 0 },
}

// compared is a comparison of args where all are numbers; ok is false for
// any others, which the built-in function compares. eq takes several to
// compare the first with.
func compared(name string, args []any) (is, ok bool) {
	holds := templateCompare[name]
	if holds == nil || len(args) < 2 || len(args) > 2 && name != "eq" {
		return false, false
	}
	first := worthOf(args[0])
	if first == nil {
		return false, false
	}
	for _, a := range args[1:] {
		other := worthOf(a)
		if other == nil {
			return false, false
		}
		is = is || holds(first.Cmp(other))
	}
	return is, true
}
