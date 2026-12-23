package commands

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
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
	is := html.UnescapeString(whole)
	if is == whole || strings.HasSuffix(is, ";") {
		is = html.UnescapeString(strings.ToLower(whole)) // &LT; in capitals
	}
	if is == strings.ToLower(whole) || strings.HasSuffix(is, ";") {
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
		switch {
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

// needles are texts to look for in one of the plain forms, by the length
// of the window of them that is a hit. They are grouped once, as they are
// made: a secret JSON file may hold many thousand values.
type needles map[int][][]byte

func (n needles) add(text []byte, window int) {
	if window > 0 {
		n[window] = append(n[window], text)
	}
}

// hider finds the secrets of a run in a text, in every encoding and cut
// short. exact are looked for as they are (valueForms): what the plain
// form cannot tell apart or would leave a quote of.
type hider struct {
	words, letters needles
	// exact are found anywhere from minSecretRun characters on.
	exact []string
}

// newHider takes the secrets and, whole, the pieces of one a message may
// quote alone.
func newHider(secrets, pieces map[string]bool) *hider {
	h := &hider{words: needles{}, letters: needles{}}
	exact := map[string]bool{}
	for v := range pieces {
		exact[v] = true
	}
	for v := range secrets {
		read := (&plain{text: []byte(v)}).levels()
		words, _ := plainForms(read[0])
		n := len(words.text)
		if n < minCut || dropped(v[0]) || dropped(v[len(v)-1]) {
			exact[v] = true
		}
		if n < minSecretRun {
			continue
		}
		h.words.add(words.text, cutLength(n))
		for _, level := range read[1:] {
			// A secret with an escape in it (a password p%41ss) is in the
			// levels of a message too.
			if words, _ = plainForms(level); len(words.text) >= minSecretRun {
				h.words.add(words.text, cutLength(len(words.text)))
			}
		}
		raw := cutLength(len(v))
		if len(v) < minCut {
			raw = len(v)
		}
		h.words.add(hex.AppendEncode(nil, []byte(v)), raw*hexChars)
		for shift := range base64Bytes {
			text := base64Inside(v, shift)
			h.letters.add(text, min(len(text), raw*base64Chars/base64Bytes))
		}
	}
	for v := range exact {
		h.exact = append(h.exact, v)
	}
	return h
}

// dropped reports whether plainForms leaves c out.
func dropped(c byte) bool {
	return c <= ' ' || c == 0x7F || strings.IndexByte("\"'`\\+", c) >= 0
}

// base64Inside are the base64 characters that v alone decides when it
// stands shift bytes into an encoded text ("user:" before a password).
func base64Inside(v string, shift int) []byte {
	const bits, perChar = 8, 6
	text := base64.StdEncoding.AppendEncode(nil, []byte(strings.Repeat("\x00", shift)+v))
	from := (shift*bits + perChar - 1) / perChar
	to := (shift + len(v)) * bits / perChar
	return text[from:to]
}

// minCased is the shortest secret found in another case or encoding inside
// a longer word: a shorter one must stand as a word of its own there (the
// secret prod is not in PRODUCT).
const minCased = minCut

// hide is msg with every secret replaced.
func (h *hider) hide(msg string) string {
	parts := strings.Split(msg, notShown)
	for i, p := range parts {
		parts[i] = cutSpans(p, h.find(p))
	}
	return strings.Join(parts, notShown)
}

// find are the places of the secrets in msg.
func (h *hider) find(msg string) []span {
	if msg == "" {
		return nil
	}
	found := exactSpans(msg, h.exact, true)
	if len(h.words) == 0 {
		return found
	}
	for _, level := range levels(msg) {
		words, letters := plainForms(level)
		for _, s := range windows(words, h.words) {
			if s.window >= minCased || standsAlone(msg, s.span) {
				found = append(found, s.span)
			}
		}
		for _, s := range windows(letters, h.letters) {
			found = append(found, base64Ends(msg, s.span))
		}
	}
	return found
}

// base64Ends is s with the characters at its ends that only a part of the
// secret decides, and the padding.
func base64Ends(msg string, s span) span {
	alphabet := func(i int) bool { return i >= 0 && i < len(msg) && msg[i] != '_' && wordByte(msg, i) }
	for n := 0; n < base64Bytes-1 && alphabet(s.from-1); n++ {
		s.from--
	}
	for n := 0; n < base64Bytes-1 && alphabet(s.to); n++ {
		s.to++
	}
	for s.to < len(msg) && msg[s.to] == '=' {
		s.to++
	}
	return s
}

// cutSpans is msg with each span (overlapping ones as one) replaced.
func cutSpans(msg string, spans []span) string {
	if len(spans) == 0 {
		return msg
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Or(a.from-b.from, b.to-a.to) })
	var b strings.Builder
	at := 0
	for i := 0; i < len(spans); {
		s := spans[i]
		for i++; i < len(spans) && spans[i].from < s.to; i++ {
			s.to = max(s.to, spans[i].to)
		}
		b.WriteString(msg[at:s.from])
		b.WriteString(notShown)
		at = s.to
	}
	b.WriteString(msg[at:])
	return b.String()
}

// hit is a place of a message that a window of a needle matches.
type hit struct {
	span
	window int
}

// rollBase is the base of the hash the windows of a text are compared by.
// It rolls: a new byte in, the oldest out.
const rollBase = 0x9E3779B97F4A7C15

// windows are the places in p of every window of the needles.
func windows(p *plain, wants needles) []hit {
	var out []hit
	for length, group := range wants {
		if length > len(p.text) {
			continue
		}
		// Of a long secret only the few windows that may be in the
		// message are kept.
		in := newMarks(len(p.text))
		roll(p.text, length, func(_ int, sum uint64) { in.set(sum) })
		wanted := map[uint64]bool{}
		for _, text := range group {
			roll(text, length, func(_ int, sum uint64) {
				if in.has(sum) {
					wanted[sum] = true
				}
			})
		}
		if len(wanted) == 0 {
			continue
		}
		roll(p.text, length, func(from int, sum uint64) {
			if wanted[sum] {
				out = append(out, hit{span{p.at[from].from, p.at[from+length-1].to}, length})
			}
		})
	}
	return out
}

// roll calls fn with the start and the hash of every window of text.
func roll(text []byte, length int, fn func(from int, sum uint64)) {
	drop := uint64(1)
	for range length {
		drop *= rollBase
	}
	sum := uint64(0)
	for i, c := range text {
		sum = sum*rollBase + uint64(c) + 1
		if i >= length {
			sum -= drop * (uint64(text[i-length]) + 1)
		}
		if i >= length-1 {
			fn(i-length+1, sum)
		}
	}
}

// exactSpans are the places of values in msg in each of their valueForms:
// where one stands as a word of its own, and with inside, one of at least
// minSecretRun characters inside a longer word too.
func exactSpans(msg string, values []string, inside bool) []span {
	var out []span
	may := quotable(msg)
	for _, v := range values {
		if v == "" || !may(v) {
			continue
		}
		for _, form := range valueForms(v) {
			for at := 0; ; {
				i := strings.Index(msg[at:], form)
				if i < 0 {
					break
				}
				s := span{at + i, at + i + len(form)}
				if inside && len(form) >= minSecretRun || standsAlone(msg, s) {
					out = append(out, s)
				}
				at = s.to
			}
		}
	}
	return out
}

// standsAlone reports whether s cuts no word of msg.
func standsAlone(msg string, s span) bool {
	return (!wordByte(msg, s.from-1) || !wordByte(msg, s.from)) && (!wordByte(msg, s.to-1) || !wordByte(msg, s.to))
}

// quotable tells of a value, before its forms are made, whether msg can
// hold it at all: no form is shorter than the value or changes a run of
// plain letters and digits, so msg holds the start of its longest one. A
// file or an answer of many thousand values costs little this way.
func quotable(msg string) func(v string) bool {
	const short, long = 4, 8
	starts := map[int]*marks{short: newMarks(len(msg)), long: newMarks(len(msg))}
	for length, m := range starts {
		roll([]byte(msg), length, func(_ int, sum uint64) { m.set(sum) })
	}
	escaped := strings.ContainsAny(msg, `\%+`)
	return func(v string) bool {
		if len(v) > len(msg) {
			return false
		}
		best, run := "", 0
		for i := 0; i <= len(v); i++ {
			if i < len(v) && v[i] != '_' && v[i] < utf8.RuneSelf && wordByte(v, i) {
				run++
				continue
			}
			if run > len(best) {
				best = v[i-run : i]
			}
			run = 0
		}
		switch {
		case best == "":
			return escaped || strings.Contains(msg, v)
		case len(best) < short:
			return strings.Contains(msg, best)
		}
		length := long
		if len(best) < long {
			length = short
		}
		may := false
		roll([]byte(best[:length]), length, func(_ int, sum uint64) { may = starts[length].has(sum) })
		return may
	}
}

// marks is a set of hashes that may hold one it was not given, never the
// other way round.
type marks struct {
	bits  []uint64
	shift int
}

const (
	marksPerByte = 16
	wordBits     = 6 // a uint64 holds 2^6 marks
	hashBits     = 64
)

// newMarks is a set for the windows of a text of n bytes.
func newMarks(n int) *marks {
	size, shift := 1<<wordBits, hashBits-wordBits
	for size < n*marksPerByte {
		size, shift = size*2, shift-1
	}
	return &marks{bits: make([]uint64, size>>wordBits), shift: shift}
}

func (m *marks) at(sum uint64) (int, uint64) {
	h := sum * rollBase >> m.shift
	return int(h >> wordBits), 1 << (h & (1<<wordBits - 1))
}

func (m *marks) set(sum uint64) { i, bit := m.at(sum); m.bits[i] |= bit }

func (m *marks) has(sum uint64) bool { i, bit := m.at(sum); return m.bits[i]&bit != 0 }
