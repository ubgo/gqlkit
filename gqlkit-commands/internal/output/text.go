package output

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Text is a value as one piece of text: a text as it is, null as nothing and
// anything else as JSON.
func Text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	}
	b, err := Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// Clean is text for a terminal: characters that would act on it are dropped,
// line breaks and tabs stay.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && acts(r) {
			return -1
		}
		return r
	}, s)
}

// OneLine is Clean on one line, for a table's cell.
func OneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case acts(r):
			return -1
		}
		return r
	}, s)
}

// Visible is text for a question, with each character that acts on a terminal
// written as its escape: the person must see that it is there. Line breaks and
// tabs of the app's own words stay.
func Visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r != '\n' && r != '\t' && acts(r) {
			q := strconv.QuoteRuneToASCII(r)
			b.WriteString(q[1 : len(q)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// acts is a control character, or one that turns the text around it or starts a
// new line.
func acts(r rune) bool {
	return unicode.IsControl(r) || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' || r == '\u2028' || r == '\u2029'
}

// EscapeControls writes the control characters JSON leaves as they are (DEL and
// U+0080 to U+009F, one of which starts a terminal command) as escapes, which
// is the same JSON.
func EscapeControls(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' {
			_, _ = fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
