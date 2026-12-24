package commands

import (
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"index/suffixarray"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// The search for the run's values in a text: secrets in the plain form of
// errors_hide.go (hider), every other value as it is written (exactSpans).

// needles are texts to look for in one of the plain forms, by the length
// of the window of them that is a hit. They are grouped once, as they are
// made: a secret JSON file may hold many thousand values.
type needles struct {
	texts map[int][][]byte
	// known are the hashes of the windows of the needles that are in no
	// texts: those of a hider that searches many texts, one after the other
	// (indexed), so that a search does not read every needle again.
	known   map[int]map[uint64]struct{}
	indexed bool
}

func newNeedles(indexed bool) needles {
	return needles{texts: map[int][][]byte{}, known: map[int]map[uint64]struct{}{}, indexed: indexed}
}

// maxIndexed is the longest needle that is indexed: each byte of one takes
// some ten times its size.
const maxIndexed = 1 << 12

func (n needles) add(text []byte, window int) {
	switch {
	case window <= 0:
	case !n.indexed || len(text) > maxIndexed:
		n.texts[window] = append(n.texts[window], text)
	default:
		if n.known[window] == nil {
			n.known[window] = map[uint64]struct{}{}
		}
		roll(text, window, func(_ int, sum uint64) { n.known[window][sum] = struct{}{} })
	}
}

// hider finds the secrets of a run in a text, in every encoding and cut
// short. exact are looked for as they are (valueForms): what the plain
// form cannot tell apart or would leave a quote of. A hider only grows: add
// makes a secret's needles once, however many texts are searched after.
type hider struct {
	words, letters needles
	// exact are found anywhere from minSecretRun characters on.
	exact []string
	// numbers are the NumberKeys of those that are numbers.
	numbers map[string]bool
	work    *effort
}

// newHider takes the secrets and, whole, the pieces of one a message may
// quote alone.
func newHider(secrets, pieces map[string]bool, work *effort) *hider {
	h := &hider{words: newNeedles(false), letters: newNeedles(false), work: work}
	for v := range secrets {
		h.add(v)
	}
	for v := range pieces {
		h.exact = append(h.exact, v)
	}
	return h
}

// add makes h find the secret v.
func (h *hider) add(v string) {
	h.work.spend(len(v))
	read := (&plain{text: []byte(v)}).levels()
	words, _ := plainForms(read[0])
	n := len(words.text)
	if n < minCut || dropped(v[0]) || dropped(v[len(v)-1]) {
		h.exact = append(h.exact, v)
	}
	if n < minSecretRun {
		return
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

// number makes h find the number of a NumberKey, however it is written.
func (h *hider) number(key string) {
	if h.numbers == nil {
		h.numbers = map[string]bool{}
	}
	h.numbers[key] = true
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
func (h *hider) hide(msg string) string { return cutSpans(msg, h.find(msg)) }

// find are the places of the secrets in msg.
func (h *hider) find(msg string) []span {
	if msg == "" {
		return nil
	}
	found := append(exactSpans(msg, h.exact, true, h.work), outside(msg, numberSpans(msg, h.numbers, h.work))...)
	if len(h.words.texts)+len(h.words.known) == 0 {
		return found
	}
	for _, level := range levels(msg) {
		h.work.spend(len(msg))
		words, letters := plainForms(level)
		for _, s := range windows(words, h.words, h.work) {
			if s.window >= minCased || standsAlone(msg, s.span) {
				found = append(found, s.span)
			}
		}
		for _, s := range windows(letters, h.letters, h.work) {
			found = append(found, base64Ends(msg, s.span))
		}
	}
	return outside(msg, found)
}

// outside are the spans without what stands in a notShown of msg: that is
// already hidden, and never searched again.
func outside(msg string, spans []span) []span {
	var done []int // where each notShown starts
	for at := 0; ; at += len(notShown) {
		i := strings.Index(msg[at:], notShown)
		if i < 0 {
			break
		}
		at += i
		done = append(done, at)
	}
	if len(done) == 0 {
		return spans
	}
	out := make([]span, 0, len(spans))
	for _, s := range spans {
		// The first one that ends after s starts.
		for _, at := range done[sort.SearchInts(done, s.from-len(notShown)+1):] {
			if at >= s.to {
				break
			}
			if s.from < at {
				out = append(out, span{s.from, at})
			}
			s.from = at + len(notShown)
		}
		if s.from < s.to {
			out = append(out, s)
		}
	}
	return out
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
func windows(p *plain, wants needles, work *effort) []hit {
	var out []hit
	places := func(length int, wanted func(sum uint64) bool) {
		work.spend(len(p.text))
		roll(p.text, length, func(from int, sum uint64) {
			if wanted(sum) {
				out = append(out, hit{span{p.at[from].from, p.at[from+length-1].to}, length})
			}
		})
	}
	for length, known := range wants.known {
		if length <= len(p.text) {
			places(length, func(sum uint64) bool { _, ok := known[sum]; return ok })
		}
	}
	for length, group := range wants.texts {
		if length > len(p.text) {
			continue
		}
		// Of a long secret only the few windows that may be in the
		// message are kept.
		in := newMarks(len(p.text))
		roll(p.text, length, func(_ int, sum uint64) { in.set(sum) })
		wanted := map[uint64]bool{}
		for _, text := range group {
			work.spend(len(text))
			roll(text, length, func(_ int, sum uint64) {
				if in.has(sum) {
					wanted[sum] = true
				}
			})
		}
		if len(wanted) > 0 {
			places(length, func(sum uint64) bool { return wanted[sum] })
		}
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
// minSecretRun characters inside a longer word too. msg is indexed once
// (a suffix array), so a value costs its own length, not that of msg.
func exactSpans(msg string, values []string, inside bool, work *effort) []span {
	var out []span
	may := quotable(msg)
	var index *suffixarray.Index
	for _, v := range values {
		work.spend(len(v) + 1)
		if v == "" || !may(v) {
			continue
		}
		if index == nil {
			index = suffixarray.New([]byte(msg))
		}
		for _, form := range valueForms(v) {
			for _, at := range index.Lookup([]byte(form), -1) {
				s := span{at, at + len(form)}
				if inside && len(form) >= minSecretRun || standsAlone(msg, s) {
					out = append(out, s)
				}
			}
		}
	}
	return outside(msg, out)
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
	lengths := []int{8, 4, 3, 2, 1} // of the starts looked for, longest first
	starts := make([]*marks, len(lengths))
	for i, length := range lengths {
		starts[i] = newMarks(len(msg))
		roll([]byte(msg), length, func(_ int, sum uint64) { starts[i].set(sum) })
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
		if best == "" {
			if escaped {
				return true
			}
			best = v
		}
		may := best == ""
		for i, length := range lengths {
			if len(best) >= length {
				roll([]byte(best[:length]), length, func(_ int, sum uint64) { may = starts[i].has(sum) })
				break
			}
		}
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
