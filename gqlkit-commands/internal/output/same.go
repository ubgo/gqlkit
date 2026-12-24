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
	rest := strings.TrimLeft(s, "+-")
	if len(s)-len(rest) > 1 {
		return "", false
	}
	mantissa, power, exponent := strings.Cut(strings.ToLower(rest), "e")
	exp := 0
	if exponent {
		var err error
		if exp, err = strconv.Atoi(power); err != nil {
			return "", false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := whole + fraction
	if whole == "" || strings.Trim(digits, "0123456789") != "" {
		return "", false
	}
	exp -= len(fraction)
	short := strings.TrimRight(digits, "0")
	exp += len(digits) - len(short)
	if short = strings.TrimLeft(short, "0"); short == "" {
		return "#0#", true
	}
	sign := ""
	if s[0] == '-' {
		sign = "-"
	}
	return "#" + sign + short + "e" + strconv.Itoa(exp) + "#", true
}

// NumberSpellings are a number as it is written, first, and as a Go program
// prints it once it decoded it: rounded to a float64 or a float32, which
// print the fewest digits that give them again, and the whole number in
// either. None when s is no number.
func NumberSpellings(s string) []string {
	key, ok := NumberKey(s)
	if !ok {
		return nil
	}
	out, seen := []string{s}, map[string]bool{key: true}
	for _, bits := range []int{64, 32} {
		f, err := strconv.ParseFloat(s, bits)
		if err != nil {
			continue // beyond what it can hold
		}
		for _, x := range []float64{f, math.Trunc(f)} {
			for _, precision := range []int{-1, 0} {
				said := strconv.FormatFloat(x, 'f', precision, bits)
				if k, ok := NumberKey(said); ok && !seen[k] {
					out, seen[k] = append(out, said), true
				}
			}
		}
	}
	return out
}

// ShortNumber is a number as Go's %v prints it once it is a float64: with
// an exponent when it is large (9.182736455463729e+17). A number beyond that
// is left as it is.
func ShortNumber(s string) string {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}
