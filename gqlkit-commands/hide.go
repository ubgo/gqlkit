package commands

import (
	"fmt"
	"html"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// hide is text with every secret in it as the Mask, whole where two overlap,
// and however the server wrote it: as it is, or with the escapes of JSON, a
// programming language, HTML or an address. One of a few letters is hidden
// where it stands alone, else the "v" of every word would go.
func hide(text string, secrets []string) string {
	hidden := make([]bool, len(text))
	for _, secret := range secrets {
		secret = strings.ReplaceAll(strings.TrimSpace(secret), "\r\n", "\n")
		for strings.Contains(secret, `\\`) { // how many there are is the escaping's
			secret = strings.ReplaceAll(secret, `\\`, `\`)
		}
		var letters []letter
		for _, r := range secret {
			letters = append(letters, spell(r))
		}
		for i := 0; len(letters) > 0 && len(text)-i >= len(letters); i++ {
			ends := []int{i}
			for _, l := range letters {
				if ends = l.after(text, ends); len(ends) == 0 {
					break
				}
			}
			for _, end := range ends {
				if len(letters) >= 4 || alone(text, i, end) {
					for j := i; j < end; j++ {
						hidden[j] = true
					}
				}
			}
		}
	}
	var out strings.Builder
	for i := range len(text) {
		if !hidden[i] {
			out.WriteByte(text[i])
		} else if i == 0 || !hidden[i-1] {
			out.WriteString(Mask)
		}
	}
	return out.String()
}

// alone reports whether no word goes on before or behind text[from:to].
func alone(text string, from, to int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	before, _ := utf8.DecodeLastRuneInString(text[:from])
	first, _ := utf8.DecodeRuneInString(text[from:])
	last, _ := utf8.DecodeLastRuneInString(text[:to])
	behind, _ := utf8.DecodeRuneInString(text[to:])
	return (!word(before) || !word(first)) && (!word(last) || !word(behind))
}

// letter is one character of a secret in every spelling: plain ones, and
// those behind a backslash.
type letter struct{ plain, escaped []string }

func spell(r rune) letter {
	s := string(r)
	l := letter{
		plain:   []string{s, html.EscapeString(s), fmt.Sprintf("&#%d;", r), fmt.Sprintf("&#x%x;", r), url.QueryEscape(s), url.PathEscape(s)},
		escaped: []string{fmt.Sprintf("u%04x", r), fmt.Sprintf("U%08x", r), fmt.Sprintf("u{%x}", r), fmt.Sprintf("x%02x", r)},
	}
	switch r {
	case '"':
		l.plain = append(l.plain, "&quot;")
	case '\'':
		l.plain = append(l.plain, "&apos;")
	case '\n':
		l.plain = append(l.plain, "\r\n")
		l.escaped = append(l.escaped, "n", `r\n`, `r\\n`)
	case '\r', '\t':
		l.escaped = append(l.escaped, map[rune]string{'\r': "r", '\t': "t"}[r])
	}
	if r > 0xffff { // JSON writes two halves
		high, low := (r-0x10000)>>10+0xd800, (r-0x10000)&0x3ff+0xdc00
		l.escaped = append(l.escaped, fmt.Sprintf(`u%04x\u%04x`, high, low), fmt.Sprintf(`u%04x\\u%04x`, high, low))
	}
	return l
}

// after are the places in text behind the letter, when it stands at one of
// starts, with any number of backslashes before it. A backslash of the secret
// is any number of them.
func (l letter) after(text string, starts []int) (ends []int) {
	backslash := l.plain[0] == `\`
	add := func(end int) {
		if slices.Contains(ends, end) {
			return
		}
		ends = append(ends, end)
		if backslash {
			starts = append(starts, end)
		}
	}
	for n := 0; n < len(starts); n++ {
		at := starts[n]
		for !backslash && at < len(text) && text[at] == '\\' {
			at++
		}
		for _, way := range l.plain {
			if end := at + len(way); end <= len(text) && strings.EqualFold(text[at:end], way) {
				add(end)
			}
		}
		if at == 0 || text[at-1] != '\\' {
			continue
		}
		for _, way := range l.escaped {
			if end := at + len(way); end <= len(text) && strings.EqualFold(text[at:end], way) {
				add(end)
			}
		}
	}
	return ends
}
