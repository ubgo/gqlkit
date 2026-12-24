package commands

import (
	"fmt"
	"html"
	"net/url"
	"strings"
	"testing"
)

// strict writes every byte of s that is no letter or digit with a format, as
// an encoder that takes no chance does.
func strict(format string) func(s string) string {
	return func(s string) string {
		var b strings.Builder
		for i := range len(s) {
			if c := s[i]; c != '_' && c < 0x80 && wordByte(s, i) {
				b.WriteByte(c)
			} else {
				_, _ = fmt.Fprintf(&b, format, c)
			}
		}
		return b.String()
	}
}

// encLayers are the encodings the guide names, as usual encoders write them and
// as strict ones do.
var encLayers = map[string]func(s string) string{
	"JSON": jsonInside, `strict JSON`: strict(`\u%04x`),
	"HTML": html.EscapeString, "strict HTML": strict("&#x%x;"), "strict HTML, decimal": strict("&#%d;"),
	"named HTML": strings.NewReplacer("&", "&amp;", "#", "&num;", ";", "&semi;", `\`, "&bsol;", "%", "&percnt;", "$", "&dollar;", "=", "&equals;", "/", "&sol;").Replace,
	"URL":        url.QueryEscape, "strict URL": strict("%%%02X"),
	"Go": goQuoted, "strict Go": strict(`\x%02x`),
	"SQL": func(s string) string { return strings.ReplaceAll(s, "'", "''") }, "shell": func(s string) string { return strings.ReplaceAll(s, "'", `'\''`) },
}

// TestASecretIsFoundThroughEveryChain (class guard, blind test 8, J75): a
// secret written as HTML by two strict encoders in a row showed, for a
// semicolon written as a number was read as no entity: the guard tried
// chains it listed by hand, none with an encoder that writes the marks of
// the one before. Every chain of one to four encodings × secrets with
// symbols × whole, the first and the last part: nothing of it is left, and
// the words around it stay.
func TestASecretIsFoundThroughEveryChain(t *testing.T) {
	matrix(t)
	t.Parallel()
	secrets := []string{"Kq7-mPz-wT9-xRb", "Kq7mPz$wT9xRb", `p;#&'/=\%w"Zq81`}
	var chain func(t *testing.T, name string, write func(string) string, depth int)
	chain = func(t *testing.T, name string, write func(string) string, depth int) {
		t.Helper()
		for i, secret := range secrets {
			if depth == maxLevels && i > 0 {
				break // one secret is enough of the many chains
			}
			whole := len(plainWords(secret))
			for _, piece := range []string{secret, cutAt(secret, 0, 5), cutAt(secret, 3, 8)} {
				if len(plainWords(piece)) < cutLength(whole) || depth == maxLevels && piece != secret {
					continue
				}
				msg := "could not sign in with [" + write(piece) + "] today"
				if got := hides(secret, msg).hideSecrets(msg); got != "could not sign in with [(not shown)] today" {
					t.Errorf("%q%s:\n  %s\n  %s", piece, name, msg, got)
				}
			}
		}
		if depth == maxLevels {
			return
		}
		for next, more := range encLayers {
			chain(t, name+", "+next, func(s string) string { return more(write(s)) }, depth+1)
		}
	}
	for first, write := range encLayers {
		t.Run(first, func(t *testing.T) {
			t.Parallel()
			chain(t, ", "+first, write, 1)
		})
	}
}

// TestNoWordIsReadAsAnEntity: what looks like an entity and is none stays as
// it is, and hides nothing.
func TestNoWordIsReadAsAnEntity(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"&#59;": ";", "&#x3b;": ";", "&#x3B;": ";", "&#0059;": ";", "&semi;": ";", "&SEMI;": ";", "&#X3B;": ";",
		"&amp;": "&", "&LT;": "<", "&#45;": "-",
		"&;": "", "&#;": "", "&nosuch;": "", "&ampfoo;": "", "&ltx;": "", "& a;": "", "&#x2d": "",
	} {
		is, n := entity([]byte(text))
		if string(is) != want || want != "" && n != len(text) {
			t.Errorf("%s reads as %q (%d), want %q", text, is, n, want)
		}
	}
	const msg = "a&#59;b and tok&ampfoo;&semi;"
	if got := hides("tok-APPAUTH-77", msg).hideSecrets(msg); got != msg {
		t.Errorf("%q became %q", msg, got)
	}
}
