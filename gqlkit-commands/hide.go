package commands

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// hide is text with every secret in it as the Mask, whole where two overlap.
// A server may write a secret with escapes, one kind around another, so both
// are decoded layer by layer, and each layer of the secret is looked for in
// each of the text. A secret of a few letters is hidden where it stands
// alone, else the "v" of every word would go.
func hide(text string, secrets []string) string {
	if len(secrets) == 0 {
		return text
	}
	hidden := make([]bool, len(text))
	said := layers(text)
	for _, secret := range secrets {
		for _, form := range layers(strings.TrimSpace(secret)) {
			if strings.TrimSpace(form.text) == "" {
				continue
			}
			short := utf8.RuneCountInString(form.text) < 4
			for _, l := range said {
				done := 0
				for _, at := range find(l.text, form.text) {
					end := at + len(form.text)
					if short && !alone(l.text, at, end) {
						continue
					}
					for i := max(done, l.from[at]); i < l.to[end-1]; i++ {
						hidden[i] = true
					}
					done = l.to[end-1]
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

// find are the places of part in text, those that overlap too, in one pass
// (Knuth, Morris, Pratt).
func find(text, part string) (places []int) {
	back := make([]int, len(part)+1)
	for i, n := 1, 0; i < len(part); i++ {
		for n > 0 && part[i] != part[n] {
			n = back[n]
		}
		if part[i] == part[n] {
			n++
		}
		back[i+1] = n
	}
	for i, n := 0, 0; i < len(text); i++ {
		for n > 0 && (n == len(part) || text[i] != part[n]) {
			n = back[n]
		}
		if text[i] == part[n] {
			n++
		}
		if n == len(part) {
			places = append(places, i+1-n)
		}
	}
	return places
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

// layer is a text with some of its escapes decoded: byte i of it was written
// as the bytes from[i] to to[i] of the first text.
type layer struct {
	text     string
	from, to []int
}

// layers are text as it is, then decoded again and again. Nobody escapes
// more than a few times.
func layers(text string) []layer {
	l := layer{text: text}
	for i := range len(text) {
		l.from, l.to = append(l.from, i), append(l.to, i+1)
	}
	all := []layer{l}
	for len(all) < 8 {
		next := l.decoded()
		if next.text == l.text {
			break
		}
		l, all = next, append(all, next)
	}
	return all
}

func (l layer) decoded() (next layer) {
	var out strings.Builder
	for i := 0; i < len(l.text); {
		plain, n := decode(l.text[i:])
		if n == 0 {
			plain, n = l.text[i:i+1], 1
		}
		out.WriteString(plain)
		for range len(plain) {
			next.from, next.to = append(next.from, l.from[i]), append(next.to, l.to[i+n-1])
		}
		i += n
	}
	// A byte that is no part of a letter is one of its own: \xe4 is ä.
	bytes, from, to := out.String(), next.from, next.to
	next = layer{}
	out.Reset()
	for i := 0; i < len(bytes); {
		r, n := utf8.DecodeRuneInString(bytes[i:])
		if r == utf8.RuneError && n == 1 {
			r = rune(bytes[i])
		}
		out.WriteRune(r)
		for range utf8.RuneLen(r) {
			next.from, next.to = append(next.from, from[i]), append(next.to, to[i+n-1])
		}
		i += n
	}
	next.text = out.String()
	return next
}

var escape = regexp.MustCompile(`^(?:\\u\{([[:xdigit:]]{1,6})\}|\\x\{([[:xdigit:]]{1,6})\}|\\U([[:xdigit:]]{8})|[\\%]u([[:xdigit:]]{4})(?:[\\%]u([[:xdigit:]]{4}))?|(?:\\x|%)([[:xdigit:]]{2})|\\([0-3]?[0-7]{1,2}))`)

// decode is what the escape at the start of text stands for, and its length:
// those of JSON, of programming languages, of HTML and of an address, and a
// quote that is doubled, as SQL has it. 0: there is none.
func decode(text string) (plain string, n int) {
	switch text[0] {
	case '+':
		return " ", 1
	case '\r': // a line may end in \n or \r\n
		return "", 1
	case '\'', '"', '`':
		return text[:1], len(text) - len(strings.TrimLeft(text, text[:1]))
	case '&':
		if end := strings.IndexByte(text[:min(len(text), 40)], ';'); end > 0 {
			if plain = html.UnescapeString(text[:end+1]); plain != text[:end+1] {
				return plain, end + 1
			}
		}
		return "", 0
	case '\\', '%':
	default:
		return "", 0
	}
	if m := escape.FindStringSubmatch(text[:min(len(text), 12)]); m != nil {
		number := func(digits string, base int) rune {
			v, _ := strconv.ParseUint(digits, base, 32)
			return rune(v)
		}
		switch {
		case m[6] != "":
			return string([]byte{byte(number(m[6], 16))}), len(m[0])
		case m[7] != "":
			return string([]byte{byte(number(m[7], 8))}), len(m[0])
		case m[4] != "":
			if both := utf16.DecodeRune(number(m[4], 16), number(m[5], 16)); both != unicode.ReplacementChar {
				return string(both), len(m[0])
			}
			return string(number(m[4], 16)), 6
		}
		return string(number(m[1]+m[2]+m[3], 16)), len(m[0])
	}
	if text[0] == '%' || len(text) == 1 {
		return "", 0
	}
	if i := strings.IndexByte("abtnvfre", text[1]); i >= 0 {
		return strings.ReplaceAll("\a\b\t\n\v\f\r\x1b"[i:i+1], "\r", ""), 2
	}
	if text[1] == '\\' {
		return `\`, 2
	}
	return "", 1
}
