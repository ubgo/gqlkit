package output

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"text/template"
)

// Numbers of an answer in a template. {{if .total}} must be false for 0 and
// {{index .list .at}} must work, so a whole number has the kind int64 and a
// decimal the kind float64; digits is one that neither holds. Each prints as a
// number whatever the verb: fmt alone writes %!f(int64=3) for "%.2f" of 3.
type (
	whole   int64
	decimal float64
	digits  struct{ json.Number }
	// null prints as empty text. It is an empty list, which {{if}} takes for
	// false and {{range}} for nothing; behind its end it counts how often it is
	// printed.
	null []*int
)

func (n null) Format(s fmt.State, _ rune) {
	*n[:1][0]++
	_, _ = fmt.Fprintf(s, fmt.FormatString(s, 's'), "")
}

func (n whole) String() string   { return strconv.FormatInt(int64(n), 10) }
func (n decimal) String() string { return strconv.FormatFloat(float64(n), 'f', -1, 64) }

func (n whole) Format(s fmt.State, verb rune)   { format(s, verb, n.String()) }
func (n decimal) Format(s fmt.State, verb rune) { format(s, verb, n.String()) }
func (n digits) Format(s fmt.State, verb rune)  { format(s, verb, n.String()) }

func format(s fmt.State, verb rune, text string) {
	as := fmt.FormatString(s, verb)
	switch verb {
	case 'd', 'b', 'o', 'O', 'x', 'X', 'c', 'U':
		if i, ok := new(big.Int).SetString(text, 10); ok {
			_, _ = fmt.Fprintf(s, as, i)
			return
		}
	case 'e', 'E', 'f', 'F', 'g', 'G':
		if f, ok := new(big.Float).SetPrec(256).SetString(text); ok {
			_, _ = fmt.Fprintf(s, as, f)
			return
		}
	}
	_, _ = fmt.Fprintf(s, as, text)
}

// forTemplate is a plain value with its numbers and nulls as a template takes
// them. nulls counts those printed.
func forTemplate(v any, nulls *int) any {
	empty := null([]*int{nulls}[:0])
	return plain(v, func(x any) any {
		n, is := x.(json.Number)
		if !is {
			return empty
		}
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return whole(i)
		}
		if f, err := n.Float64(); err == nil && equal(decimal(f), digits{n}) {
			return decimal(f)
		}
		return digits{n}
	})
}

// templateFuncs compare numbers of any kind: text/template refuses 3.5 with 3.
var templateFuncs = template.FuncMap{
	"eq": func(a any, more ...any) (bool, error) {
		if len(more) == 0 {
			return false, errors.New("missing argument for comparison")
		}
		for _, b := range more {
			if equal(a, b) {
				return true, nil
			}
		}
		return false, nil
	},
	"ne": func(a, b any) bool { return !equal(a, b) },
	"lt": func(a, b any) (bool, error) { c, err := compare(a, b); return c < 0, err },
	"le": func(a, b any) (bool, error) { c, err := compare(a, b); return c <= 0, err },
	"gt": func(a, b any) (bool, error) { c, err := compare(a, b); return c > 0, err },
	"ge": func(a, b any) (bool, error) { c, err := compare(a, b); return c >= 0, err },
}

func equal(a, b any) bool {
	x, y := rational(a), rational(b)
	if x != nil && y != nil {
		return x.Cmp(y) == 0
	}
	if _, is := a.(null); is {
		a = nil
	}
	if _, is := b.(null); is {
		b = nil
	}
	switch a.(type) {
	case nil, string, bool:
		return a == b
	}
	return false
}

func compare(a, b any) (int, error) {
	if x, y := rational(a), rational(b); x != nil && y != nil {
		return x.Cmp(y), nil
	}
	s, isText := a.(string)
	t, both := b.(string)
	switch {
	case !isText || !both:
		return 0, errors.New("incompatible types for comparison")
	case s < t:
		return -1, nil
	case s > t:
		return 1, nil
	}
	return 0, nil
}

// maxExponent keeps a number like 1e999999999 from filling the memory.
const maxExponent = 5000

// rational is a number's exact value, nil for anything else.
func rational(v any) *big.Rat {
	var text string
	switch t := v.(type) {
	case fmt.Stringer:
		text = t.String()
	case int, float64:
		text = fmt.Sprint(t)
	default:
		return nil
	}
	f, ok := new(big.Float).SetString(text)
	if !ok || f.MantExp(nil) > maxExponent || f.MantExp(nil) < -maxExponent {
		return nil
	}
	r, _ := new(big.Rat).SetString(text)
	return r
}
