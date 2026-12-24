package output

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SameText is a text two JSON values share when a Go program that decoded
// one could print the other: field names in any case and order, a number
// as a float64 holds it (two that differ only beyond its 16 digits are the
// same), a time in any zone, U+FFFD for half of a surrogate pair.
func SameText(v any) string {
	switch t := v.(type) {
	case map[string]any:
		parts := make([]string, 0, len(t))
		for k, x := range t {
			parts = append(parts, strconv.Quote(Fold(GoText(k)))+":"+SameText(x))
		}
		slices.Sort(parts)
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			parts[i] = SameText(x)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return strconv.FormatFloat(f, 'g', -1, 64)
		}
		return t.String()
	case string:
		if at, err := time.Parse(time.RFC3339Nano, t); err == nil {
			return "time " + at.UTC().Format(time.RFC3339Nano)
		}
		return strconv.Quote(GoText(t))
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// NumberKey is one text for every way to write a number (1200, 1200.0,
// 1.2e3, 12e2), exact whatever its length; ok is false when s is not one. It
// starts and ends with #, so no key is a part of another.
func NumberKey(s string) (key string, ok bool) {
	digits, exp, negative, ok := numberParts(s)
	switch {
	case !ok:
		return "", false
	case digits == "0":
		return "#0#", true
	case negative:
		digits = "-" + digits
	}
	return "#" + digits + "e" + strconv.Itoa(exp) + "#", true
}

// numberParts are a number's digits, with no zero at either end, and the
// power of ten they are multiplied with; "0" and 0 for zero.
func numberParts(s string) (digits string, exp int, negative, ok bool) {
	rest := strings.TrimLeft(s, "+-")
	if len(s)-len(rest) > 1 {
		return "", 0, false, false
	}
	mantissa, power, exponent := strings.Cut(strings.ToLower(rest), "e")
	if exponent {
		var err error
		if exp, err = strconv.Atoi(power); err != nil {
			return "", 0, false, false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits = whole + fraction
	if whole == "" || strings.Trim(digits, "0123456789") != "" {
		return "", 0, false, false
	}
	exp -= len(fraction)
	short := strings.TrimRight(digits, "0")
	exp += len(digits) - len(short)
	if short = strings.TrimLeft(short, "0"); short == "" {
		return "0", 0, false, true
	}
	return short, exp, s[0] == '-', true
}

// Spelling is a number as a Go program prints another one it decoded.
type Spelling struct {
	Text string
	// Decoded marks what a float64 or a float32 holds of the number; the
	// others are that made whole.
	Decoded bool
}

// NumberSpellings are a number as it is written, first, and as a Go program
// prints it once it decoded it: rounded to a float64 or a float32, which
// print the fewest digits that give them again, and the whole number in
// either. Each has a value of its own (NumberKey); NumberTexts are the ways
// to write one value. None when s is no number.
func NumberSpellings(s string) []Spelling {
	key, ok := NumberKey(s)
	if !ok {
		return nil
	}
	out, seen := []Spelling{{s, true}}, map[string]bool{key: true}
	add := func(said string, decoded bool) {
		if k, ok := NumberKey(said); ok && !seen[k] {
			out, seen[k] = append(out, Spelling{said, decoded}), true
		}
	}
	for _, decoded := range []bool{true, false} { // the closest ones first
		for _, bits := range []int{64, 32} {
			f, err := strconv.ParseFloat(s, bits)
			switch {
			case err != nil: // beyond what it can hold
			case decoded:
				add(strconv.FormatFloat(f, 'f', -1, bits), true)
			default:
				add(strconv.FormatFloat(f, 'f', 0, bits), false)
				add(strconv.FormatFloat(math.Trunc(f), 'f', -1, bits), false)
				add(strconv.FormatFloat(math.Trunc(f), 'f', 0, bits), false)
			}
		}
	}
	return out
}

// NumberTexts are the usual ways to write one number, s first: in plain
// digits, with an exponent (1.25e7), and as Go's %v and %e print it once it
// is a float64, where those keep all of it. Only s when it is no number, or
// too large to write out.
func NumberTexts(s string) []string {
	out := []string{s}
	digits, exp, negative, ok := numberParts(s)
	if !ok || max(exp, -exp) > maxExponent {
		return out
	}
	same, _ := NumberKey(s)
	add := func(text string) {
		if negative {
			text = "-" + text
		}
		if key, _ := NumberKey(text); key == same && !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	add(plainDigits(digits, exp))
	short := digits[:1]
	if len(digits) > 1 {
		short += "." + digits[1:]
	}
	add(short + "e" + strconv.Itoa(exp+len(digits)-1))
	if f, err := strconv.ParseFloat(strings.TrimLeft(s, "+-"), 64); err == nil {
		add(strconv.FormatFloat(f, 'g', -1, 64))
		add(strconv.FormatFloat(f, 'e', 6, 64))
	}
	return out
}

// Digits is how many digits a number has in plain decimal, with no zeros at
// the end of a fraction, however s writes it: 1.25E7 has eight, as 12500000
// has, and 5.000 one. 0 when s is no number.
func Digits(s string) int {
	digits, exp, _, ok := numberParts(s)
	switch {
	case !ok:
		return 0
	case exp >= 0:
		return len(digits) + exp
	}
	return max(len(digits), 1-exp)
}

// plainDigits writes digits times ten to the power exp.
func plainDigits(digits string, exp int) string {
	if exp >= 0 {
		return digits + strings.Repeat("0", exp)
	}
	if len(digits) <= -exp {
		digits = strings.Repeat("0", 1-exp-len(digits)) + digits
	}
	return digits[:len(digits)+exp] + "." + digits[len(digits)+exp:]
}
