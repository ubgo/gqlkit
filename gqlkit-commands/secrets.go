package commands

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// redacted stands for a secret in an error line, a dry run and a question.
const redacted = "[redacted]"

// secretSet are the secrets a run knows. Adding one and looking for all of them
// both take a time that does not grow with their number: an answer may hold
// thousands.
type secretSet struct {
	mu sync.Mutex
	// ctx ends the work of a run that was interrupted.
	ctx context.Context
	// forms are the ways a secret may be written; starts are what each begins
	// with, cutAfter bytes or all of a shorter one, and lengths those there are.
	forms, starts map[string]bool
	lengths       [cutAfter + 1]bool
	// long are the forms with more than a start, in order once sorted is set.
	long   []string
	sorted bool
}

// Lengths of a secret. One under wholeWord is hidden only where it stands
// alone: "7" is in every other word. cutAfter is how much of a longer one is
// enough to know it by, for a server that quotes only its start.
const (
	wholeWord = 4
	cutAfter  = 8
)

// add makes values secrets of the run, in each encoding a server or a library
// may quote them in.
func (s *secretSet) add(values ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range values {
		if s.ctx.Err() != nil {
			return // nothing but "interrupted" is printed now
		}
		if strings.TrimSpace(v) == "" {
			continue
		}
		forms := []string{v, strings.TrimSpace(v)}
		if len(v) >= wholeWord {
			quoted, _ := output.Marshal(v)
			raw := []byte(v)
			escaped, _ := json.Marshal(v) // as most servers write it, "<" as \u003c
			for _, text := range [][]byte{quoted, escaped} {
				// JSON in a text of JSON: a server that quotes the variables.
				again, _ := output.Marshal(unquoted(string(text)))
				forms = append(forms, unquoted(string(text)), unquoted(string(again)))
			}
			// SQL doubles a quote, and a log folds the blanks.
			forms = append(forms, strings.ReplaceAll(v, "'", "''"), strings.Join(strings.Fields(v), " "))
			forms = append(forms, unquoted(strconv.Quote(v)), unquoted(strconv.QuoteToASCII(v)), url.QueryEscape(v), url.PathEscape(v), hex.EncodeToString(raw),
				base64.RawStdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw))
		}
		for _, f := range forms {
			s.addForm(lower(f))
		}
	}
}

func (s *secretSet) addForm(f string) {
	if s.forms[f] {
		return
	}
	n := min(len(f), cutAfter)
	s.forms[f], s.starts[f[:n]], s.lengths[n] = true, true, true
	if len(f) > n {
		s.long, s.sorted = append(s.long, f), false
	}
}

// unquoted is a quoted text without its quotes.
func unquoted(s string) string { return s[1 : len(s)-1] }

// lower is s with its ASCII letters in lower case: every byte keeps its place.
func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// hide is text with every secret replaced, in any case, also one that is cut
// short, or written in HTML, or in HTML twice.
func (s *secretSet) hide(text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sorted {
		slices.Sort(s.long)
		s.sorted = true
	}
	covered := make([]bool, len(text))
	from := make([]int, len(text)+1) // where each byte read came from
	for i := range from {
		from[i] = i
	}
	for read, times := text, 0; times < 3; times++ {
		if !s.cover(read, from, covered) {
			return redacted
		}
		plain, places := unescaped(read, from)
		if plain == read {
			break
		}
		read, from = plain, places
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		switch {
		case !covered[i]:
			b.WriteByte(text[i])
		case i == 0 || !covered[i-1]:
			b.WriteString(redacted)
		}
	}
	return b.String()
}

// cover marks the places of a text where a secret stands. It is false when the
// run was interrupted before the end of a long one.
func (s *secretSet) cover(text string, from []int, covered []bool) bool {
	low := lower(text)
	for i := range len(low) {
		if i%(1<<16) == 1<<16-1 && s.ctx.Err() != nil {
			return false
		}
		for n := 1; n <= min(cutAfter, len(low)-i); n++ {
			if !s.lengths[n] || !s.starts[low[i:i+n]] || n < wholeWord && !alone(text, i, i+n) {
				continue
			}
			for at, end := from[i], from[i+s.longest(low[i:], n)]; at < end; at++ {
				covered[at] = true
			}
		}
	}
	return true
}

// longest is how many bytes a text that begins with a form's start of n shares
// with a form: the one that shares most is beside the text in their order.
func (s *secretSet) longest(text string, n int) int {
	if n < cutAfter {
		return n
	}
	at, _ := slices.BinarySearch(s.long, text)
	for _, f := range s.long[max(at-1, 0):min(at+1, len(s.long))] {
		same := 0
		for same < min(len(f), len(text)) && f[same] == text[same] {
			same++
		}
		n = max(n, same)
	}
	return n
}

var htmlEntity = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);?`)

// unescaped is a text with its HTML entities read once, and where each byte of
// it came from.
func unescaped(text string, from []int) (plain string, places []int) {
	var b strings.Builder
	last := 0
	copied := func(to int) {
		b.WriteString(text[last:to])
		places = append(places, from[last:to]...)
	}
	for _, m := range htmlEntity.FindAllStringIndex(text, -1) {
		copied(m[0])
		is := html.UnescapeString(text[m[0]:m[1]])
		b.WriteString(is)
		for range len(is) {
			places = append(places, from[m[0]])
		}
		last = m[1]
	}
	copied(len(text))
	return b.String(), append(places, from[len(text)])
}

// alone is whether text[from:to] is a word of its own.
func alone(text string, from, to int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:from])
	after, _ := utf8.DecodeRuneInString(text[to:])
	inWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	return !inWord(before) && !inWord(after)
}

// hideIn is a copy of a decoded value with the secrets in its texts and numbers
// replaced.
func (s *secretSet) hideIn(v any) any {
	switch t := v.(type) {
	case nil, bool:
		return v
	case *output.Object:
		out := &output.Object{Values: map[string]any{}}
		for _, k := range t.Keys {
			out.Set(s.hide(k), s.hideIn(t.Values[k]))
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = s.hideIn(x)
		}
		return out
	}
	text := output.Text(v)
	if hidden := s.hide(text); hidden != text {
		return hidden
	}
	return v
}

// runKey is the context key of the run.
type runKey struct{}

// MarkSecret is Ctx.MarkSecret for a Sender, which has the run's context only.
func MarkSecret(ctx context.Context, values ...string) {
	if r, ok := ctx.Value(runKey{}).(*run); ok {
		r.secrets.add(values...)
	}
}
