package commands

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html"
	"net/url"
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

// secretSet are the secrets a run knows.
type secretSet struct {
	mu sync.Mutex
	// forms are the ways a secret may be written, the longest first.
	forms []string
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
			forms = append(forms, unquoted(strconv.Quote(v)), unquoted(strconv.QuoteToASCII(v)), html.EscapeString(v), url.QueryEscape(v), url.PathEscape(v), hex.EncodeToString(raw),
				base64.RawStdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw))
		}
		for _, f := range forms {
			if f = lower(f); !slices.Contains(s.forms, f) {
				s.forms = append(s.forms, f)
			}
		}
	}
	slices.SortStableFunc(s.forms, func(a, b string) int { return len(b) - len(a) })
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
// short.
func (s *secretSet) hide(text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	low := lower(text)
	covered := make([]bool, len(text))
	for _, f := range s.forms {
		start := f[:min(len(f), cutAfter)]
		for from := 0; ; {
			at := strings.Index(low[from:], start)
			if at < 0 {
				break
			}
			at += from
			end := at + len(start)
			for end-at < len(f) && end < len(low) && low[end] == f[end-at] {
				end++
			}
			from = end
			if len(f) < wholeWord && !alone(text, at, end) {
				continue
			}
			for i := at; i < end; i++ {
				covered[i] = true
			}
		}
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
