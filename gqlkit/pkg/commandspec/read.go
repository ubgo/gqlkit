package commandspec

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// How a text is read as a kind. A flag and a default a hook writes are read
// by the same functions, so a default the generator takes is one a run can
// send.

// ReadWord reads one text as a whole number (int64), a finite number (the
// exact json.Number typed) or a bool, the spaces around it ignored; ok is
// false when it is not one. Any other kind is the text.
func ReadWord(kind, s string) (v any, ok bool) {
	word := strings.TrimSpace(s)
	switch kind {
	case ArgInt:
		n, err := strconv.ParseInt(word, 10, 64)
		return n, err == nil
	case ArgFloat:
		// Checked as a float64, sent with the digits typed: a long decimal
		// keeps them (the server's scalar decides its own precision).
		n, ok := decimal(word)
		_, err := strconv.ParseFloat(word, 64)
		return n, ok && err == nil
	case ArgBool:
		b, err := strconv.ParseBool(word)
		return b, err == nil
	}
	return s, true
}

// decimalText is a decimal number as people write one: a sign, leading
// zeros, and a point with digits on either side of it.
var decimalText = regexp.MustCompile(`^([+-]?)0*(\d*)(?:\.(\d*))?([eE][+-]?\d+)?$`)

// decimal is a decimal number's text as the JSON number it means, with
// every digit after the leading zeros kept: ".5" is 0.5, "5." is 5, "+1.5"
// is 1.5 and "007" is 7, as a whole number's text takes "+5" and "007".
// Another notation (hex, 1_000) is not one; the caller checks that there
// is a digit and the range (strconv.ParseFloat).
func decimal(s string) (json.Number, bool) {
	m := decimalText.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	sign, whole, part, exp := strings.TrimPrefix(m[1], "+"), m[2], m[3], m[4]
	if whole == "" {
		whole = "0"
	}
	if part != "" {
		part = "." + part
	}
	return json.Number(sign + whole + part + exp), true
}

// MatchChoice is the choice s names: the one written exactly so, else the
// one it is in another case. A word that could be two of them (Low, of low
// and LOW) names none.
func MatchChoice(choices []string, s string) (string, bool) {
	var same []string
	for _, ch := range choices {
		if ch == s {
			return s, true
		}
		if strings.EqualFold(ch, s) {
			same = append(same, ch)
		}
	}
	if len(same) == 1 {
		return same[0], true
	}
	return "", false
}
