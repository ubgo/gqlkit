package commands

import (
	"bytes"
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Finding a secret in a message (see errors.go for the contract). A server
// seldom quotes a value as it got it: it writes JSON in JSON, HTML, a URL,
// SQL, a log line in capitals, base64, or the first part and three dots.
// So a message and a secret are compared in one plain form, plainForm,
// which every such encoding of a text shares, and each place of the plain
// form knows the bytes of the message it came from.

// A cut piece of a secret is a secret from half its length on, but never
// one shorter than minCut (it would be found in plain words) and always
// one of maxCut. A secret shorter than minCut is found whole only. Lengths
// are those of the plain form. The guide (docs/choosing/commands-secrets.md,
// "What an error line hides") states these numbers.
const (
	minCut = 6
	maxCut = 12
)

// cutLength is the length of the shortest piece of a secret of n
// characters that is hidden.
func cutLength(n int) int {
	if n < minCut {
		return n
	}
	return min(max(minCut, (n+1)/2), maxCut)
}

// A base64 text holds three bytes in four characters, a hex one a byte in
// two.
const (
	base64Bytes, base64Chars = 3, 4
	hexChars                 = 2
)

// plain is a text without what an encoding adds: at[i] is where byte i of
// text came from. A secret, which may be a whole file, is only looked for,
// so its plain has no at (nil).
type plain struct {
	text []byte
	at   []span
}

// span is a piece of a message, from its first byte to past its last.
type span struct{ from, to int }

// add adds a byte that came from the n bytes of from at i.
func (p *plain) add(b byte, from *plain, i, n int) {
	p.text = append(p.text, b)
	if from.at != nil {
		p.at = append(p.at, span{from.at[i].from, from.at[i+n-1].to})
	}
}

// like is an empty plain for what p is read as.
func (p *plain) like() *plain {
	out := &plain{text: make([]byte, 0, len(p.text))}
	if p.at != nil {
		out.at = make([]span, 0, len(p.at))
	}
	return out
}

// maxLevels is how many encodings in one another are undone (HTML in JSON
// in a URL is three).
const maxLevels = 4

// levels are s and what it reads as when its escapes are resolved, once,
// twice and so on, until none is left.
func levels(s string) []*plain {
	at := make([]span, len(s))
	for i := range at {
		at[i] = span{i, i + 1}
	}
	return (&plain{text: []byte(s), at: at}).levels()
}

func (p *plain) levels() []*plain {
	out := []*plain{p}
	for range maxLevels {
		if p = p.decoded(); p == nil {
			break
		}
		out = append(out, p)
	}
	return out
}

// decoded is p with each escape resolved once: \\, \n, \x41, \u0041, %41,
// &lt; and &#60;; nil when it has none.
func (p *plain) decoded() *plain {
	if !slices.ContainsFunc(p.text, func(c byte) bool { return c == '\\' || c == '%' || c == '&' }) {
		return nil
	}
	out, found := p.like(), false
	for i := 0; i < len(p.text); {
		is, n := escape(p.text[i:])
		if n == 0 {
			out.add(p.text[i], p, i, 1)
			i++
			continue
		}
		found = true
		for _, c := range is {
			out.add(c, p, i, n)
		}
		i += n
	}
	if !found {
		return nil
	}
	return out
}

// escape is what the escape at the start of t stands for and its length; 0
// when there is none. Its letters are read in capitals too: a log may
// write the encoded text so.
func escape(t []byte) (is []byte, n int) {
	switch {
	case t[0] == '&':
		return entity(t)
	case t[0] == '%':
		if code, ok := hexNumber(t[1:], 2); ok {
			return []byte{byte(code)}, 3
		}
	case t[0] != '\\' || len(t) == 1:
	case t[1] == 'x' || t[1] == 'X':
		if code, ok := hexNumber(t[2:], 2); ok {
			return []byte{byte(code)}, 4
		}
	case t[1] == 'u' || t[1] == 'U':
		if is, n = wide(t); n > 0 {
			return is, n
		}
		return t[1:2], 2
	case strings.IndexByte("abfnrtvABFNRTV0", t[1]) >= 0:
		return []byte{' '}, 2 // control characters, all left out later
	}
	if t[0] == '\\' && len(t) > 1 {
		return t[1:2], 2
	}
	return nil, 0
}

// Characters above U+FFFF: \uD83D\uDE00 writes one in two halves, and
// \U0001F600 in eight digits.
const (
	highHalf, lowHalf, halfEnd = 0xD800, 0xDC00, 0xE000
	halfBits, aboveHalves      = 10, 0x10000
	lastPlane                  = 0x10
)

// wide is the character of a \u or \U escape and the escape's length.
func wide(t []byte) ([]byte, int) {
	const short, long = 4, 8
	code, ok := hexNumber(t[2:], short)
	if !ok {
		return nil, 0
	}
	n := 2 + short
	if t[1] == 'U' && code <= lastPlane {
		if all, ok := hexNumber(t[2:], long); ok {
			code, n = all, 2+long
		}
	}
	if code >= highHalf && code < lowHalf && len(t) > n+1 && t[n] == '\\' {
		if low, ok := hexNumber(t[n+2:], short); ok && low >= lowHalf && low < halfEnd {
			code, n = aboveHalves+(code-highHalf)<<halfBits+low-lowHalf, 2*n
		}
	}
	return utf8.AppendRune(nil, rune(code)), n
}

// hexNumber is the number n hex digits at the start of t write.
func hexNumber(t []byte, n int) (uint32, bool) {
	if len(t) < n {
		return 0, false
	}
	v := uint32(0)
	for _, c := range t[:n] {
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c >= 'a' && c <= 'f':
			c -= 'a' - 10
		case c >= 'A' && c <= 'F':
			c -= 'A' - 10
		default:
			return 0, false
		}
		v = v<<4 | uint32(c)
	}
	return v, true
}

// maxEntity is the length of the longest HTML entity.
const maxEntity = 33

// entity is the HTML entity at the start of t.
func entity(t []byte) ([]byte, int) {
	end := bytes.IndexByte(t[:min(len(t), maxEntity)], ';')
	if end < 0 {
		return nil, 0
	}
	whole := string(t[:end+1])
	// What ends in the semicolon was not read to its end (&ampfoo;), but a
	// semicolon alone is one written as an entity (&#59;).
	none := func(is string) bool { return strings.HasSuffix(is, ";") && is != ";" }
	is := html.UnescapeString(whole)
	if none(is) {
		is = html.UnescapeString(strings.ToLower(whole)) // &LT; in capitals
	}
	if none(is) {
		return nil, 0
	}
	return []byte(is), end + 1
}

// plainForms are the two plain forms of a level. Both are without what quoting
// adds or a log collapses: white space, control characters, quotes and
// backslashes. words is in one case and without + (a space in a URL); it
// is where a text is looked for. letters keeps its case, and + and / for
// the - and _ of base64's URL form; it is where base64 is looked for.
func plainForms(d *plain) (words, letters *plain) {
	words, letters = d.like(), d.like()
	for i := 0; i < len(d.text); {
		if c := d.text[i]; c < utf8.RuneSelf {
			switch {
			case c <= ' ' || c == 0x7F || strings.IndexByte("\"'`\\", c) >= 0:
			case c == '-':
				letters.add('+', d, i, 1)
				words.add(c, d, i, 1)
			case c == '_':
				letters.add('/', d, i, 1)
				words.add(c, d, i, 1)
			case c == '+':
				letters.add(c, d, i, 1)
			default:
				letters.add(c, d, i, 1)
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				words.add(c, d, i, 1)
			}
			i++
			continue
		}
		r, size := utf8.DecodeRune(d.text[i:])
		if output.IsHalf(d.text[i:]) {
			r, size = utf8.RuneError, len("\uFFFD") // as a \ud83d reads here
		}
		switch {
		case r == utf8.RuneError && size > 1:
			for _, b := range []byte("\uFFFD") {
				words.add(b, d, i, size)
			}
		case r == utf8.RuneError:
			words.add(d.text[i], d, i, size) // no text; compared as it is
		case unicode.IsSpace(r) || unicode.IsControl(r):
		default:
			for _, b := range utf8.AppendRune(nil, unicode.ToLower(unicode.ToUpper(r))) {
				words.add(b, d, i, size)
			}
		}
		if r != utf8.RuneError || size > 1 {
			letters.add('.', d, i, size) // in no base64 text
		}
		i += size
	}
	return words, letters
}
