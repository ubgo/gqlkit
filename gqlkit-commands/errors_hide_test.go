package commands

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"math/rand"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func jsonInside(s string) string { b, _ := json.Marshal(s); return string(b[1 : len(b)-1]) }

// everyByte writes each byte of s with a format.
func everyByte(s, format string) string {
	var b strings.Builder
	for i := range len(s) {
		_, _ = fmt.Fprintf(&b, format, s[i])
	}
	return b.String()
}

// cutAt is runes from to to of s, in eighths of it.
func cutAt(s string, from, to int) string {
	r := []rune(s)
	return string(r[len(r)*from/8 : (len(r)*to+7)/8])
}

// leakForms are the ways a server repeats a text: each encoding, encodings
// in one another, the ways a text is quoted, and cut short.
var leakForms = map[string]func(s string) string{
	"as it is":                 func(s string) string { return s },
	"JSON":                     jsonInside,
	"JSON in JSON":             func(s string) string { return jsonInside(jsonInside(s)) },
	"JSON three times":         func(s string) string { return jsonInside(jsonInside(jsonInside(s))) },
	"ASCII JSON":               func(s string) string { return asciiJSON(jsonInside(s), "%04X") },
	"ASCII JSON in JSON":       func(s string) string { return jsonInside(asciiJSON(jsonInside(s), "%04x")) },
	"HTML":                     html.EscapeString,
	"HTML twice":               func(s string) string { return html.EscapeString(html.EscapeString(s)) },
	"HTML in JSON":             func(s string) string { return jsonInside(html.EscapeString(s)) },
	"HTML named and hex":       strings.NewReplacer(`"`, "&quot;", "'", "&#x27;", "<", "&lt;", ">", "&gt;", "&", "&amp;", "Ç", "&Ccedil;").Replace,
	"URL query":                url.QueryEscape,
	"URL path":                 url.PathEscape,
	"URL twice":                func(s string) string { return url.QueryEscape(url.QueryEscape(s)) },
	"JSON in a URL":            func(s string) string { return url.QueryEscape(jsonInside(s)) },
	"every byte in a URL":      func(s string) string { return everyByte(s, "%%%02x") },
	`every byte as \x`:         func(s string) string { return everyByte(s, `\x%02x`) },
	"Go":                       goQuoted,
	"SQL":                      func(s string) string { return strings.ReplaceAll(s, "'", "''") },
	"SQL with backslashes":     strings.NewReplacer("'", `\'`, `"`, `\"`, `\`, `\\`).Replace,
	"shell":                    func(s string) string { return strings.ReplaceAll(s, "'", `'\''`) },
	"upper case":               strings.ToUpper,
	"lower case":               strings.ToLower,
	"upper case JSON":          func(s string) string { return strings.ToUpper(jsonInside(s)) },
	"base64":                   func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
	"base64 for URLs":          func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) },
	"base64 after one byte":    func(s string) string { return base64.StdEncoding.EncodeToString([]byte("u" + s)) },
	"base64 of a login":        func(s string) string { return base64.StdEncoding.EncodeToString([]byte("al:" + s + "\n")) },
	"base64 after two bytes":   func(s string) string { return base64.URLEncoding.EncodeToString([]byte("u:" + s + "}")) },
	"base64 in lines":          func(s string) string { return inLines(base64.StdEncoding.EncodeToString([]byte(s)), 7) },
	"base64 in a URL":          func(s string) string { return url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(s))) },
	"hex":                      func(s string) string { return hex.EncodeToString([]byte(s)) },
	"hex in capitals":          func(s string) string { return strings.ToUpper(hex.EncodeToString([]byte(s))) },
	"hex with spaces":          func(s string) string { return everyByte(s, "%02x ") },
	"the first half":           func(s string) string { return cutAt(s, 0, 4) + "..." },
	"the first three quarters": func(s string) string { return cutAt(s, 0, 6) + "…" },
	"the last half":            func(s string) string { return "***" + cutAt(s, 4, 8) },
	"the middle":               func(s string) string { return "..." + cutAt(s, 2, 6) + "..." },
	"a cut one in JSON":        func(s string) string { return jsonInside(cutAt(s, 0, 5)) },
	"a cut one in base64":      func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s))[:len(s)] },
	"a cut one in capitals":    func(s string) string { return strings.ToUpper(cutAt(s, 3, 8)) },
}

func inLines(s string, width int) string {
	var b strings.Builder
	for i := range len(s) {
		if i > 0 && i%width == 0 {
			b.WriteString("\r\n")
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// showsPiece is a piece of said, of at least n bytes, that out shows.
func showsPiece(out, said string, n int) string {
	for i := 0; i+n <= len(said); i++ {
		if strings.Contains(out, said[i:i+n]) {
			return said[i : i+n]
		}
	}
	return ""
}

// hides is the hider of one secret for msg, as a run that read it has it.
func hides(secret, msg string) known {
	s := &seen{secrets: []string{secret}}
	return s.known(msg, nil, nil, nil)
}

// F8: a secret the server encoded again or cut short was shown. Every form
// is tried on secrets of many shapes, inside a sentence whose own words
// stay.
func TestSecretHiddenInEveryEncoding(t *testing.T) {
	t.Parallel()
	for _, secret := range []string{
		leakSecret, `a"b'c<d>&Secret1`, "tok-APPAUTH-77", "Zz9/+=kQ_-7", "correct horse  battery\tstaple", "p%41ss%2Fw0rd%", `C:\new\table\x41b`,
		"-----BEGIN KEY-----\nMIIBOgIBAAJBAK\nq9ZzQ==\n-----END KEY-----\n", "пароль-Ünïcödé-密码", "\U0001F511 key-\U0001F600-55", "acme-key-Zq9HqLyjWDarjtT1zdp7dcx", "&lt;q9zz&amp;", "12345678", `"quoted-pass"`, "MiXeDcAsE",
	} {
		for form, write := range leakForms {
			said := write(secret)
			if cut := strings.Trim(plainWords(said), ".…*"); plainWords(secret) != cut && strings.Contains(plainWords(secret), cut) && len(cut) < cutLength(len(plainWords(secret))) {
				continue // under the limit the guide states
			}
			msg := "could not sign in with [" + said + "] today"
			got := hides(secret, msg).hideSecrets(msg)
			left := ""
			for _, level := range levelWords(got) {
				left += showsPiece(level, plainWords(secret), cutLength(len(plainWords(secret))))
			}
			if strings.Contains(form, "base64") || strings.Contains(form, "hex") {
				left += showsPiece(got, said, 9)
			}
			if left != "" || !strings.HasPrefix(got, "could not sign in with [") || !strings.HasSuffix(got, "] today") || !strings.Contains(got, notShown) {
				t.Errorf("%q, %s:\n  %s\n  %s\n  shows %q", secret, form, msg, got, left)
			}
		}
	}
}

// plainWords is s in the form a secret is looked for in.
func plainWords(s string) string {
	words, _ := plainForms(levels(s)[0])
	return string(words.text)
}

// levelWords is plainWords of every level of s.
func levelWords(s string) []string {
	var out []string
	for _, level := range levels(s) {
		words, _ := plainForms(level)
		out = append(out, string(words.text))
	}
	return out
}

// Every encoding of any text has the plain form of the text itself: random
// texts of the characters encodings change.
func TestPlainFormIsOneForEveryEncoding(t *testing.T) {
	matrix(t)
	t.Parallel()
	const seed = 8
	rnd := rand.New(rand.NewSource(seed))
	alphabet := []rune(`abnrtuxzAFU0149 "'\/<>&;%#+-_=.,` + "\n\t\r\u00a0éÇ密\U0001F600")
	whole := []string{"JSON", "JSON in JSON", "JSON three times", "ASCII JSON", "ASCII JSON in JSON", "HTML", "HTML in JSON", "URL query", "URL path", "URL twice", "JSON in a URL", "every byte in a URL", `every byte as \x`, "Go", "shell", "SQL", "SQL with backslashes", "upper case", "lower case"}
	for range 20000 {
		r := make([]rune, 1+rnd.Intn(20))
		for i := range r {
			r[i] = alphabet[rnd.Intn(len(alphabet))]
		}
		s := string(r)
		want := levelWords(s)
		for _, form := range whole {
			said := leakForms[form](s)
			if !slices.ContainsFunc(levelWords(said), func(got string) bool { return slices.Contains(want, got) }) {
				t.Fatalf("%q as %s, %q: no level reads %q", s, form, said, want)
			}
		}
	}
}

// The limit the guide states: a piece under half of a secret, or under 6
// characters, is not found; a short secret in other words neither. So the
// server's own words stay.
func TestHideLeavesWordsAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ secret, msg, want string }{
		{"tok-APPAUTH-77", "token tok-AP... is expired", "token tok-AP... is expired"},
		{"tok-APPAUTH-77", "token tok-APP... is expired", "token (not shown)... is expired"},
		{"acme-key-Zq9HqLyjWDarjtT1zdp7dcx", "key acme-key-Zq… is bad", "key acme-key-Zq… is bad"},
		{"acme-key-Zq9HqLyjWDarjtT1zdp7dcx", "key acme-key-Zq9… is bad", "key (not shown)… is bad"},
		{"hunt", "HUNT is a HUNTER, hunter", "(not shown) is a HUNTER, (not shown)er"},
		{"abc", "abc is in abcd and ABC", "(not shown) is in abcd and ABC"},
		{"7", "7 of 17", "(not shown) of 17"},
		{`{"name":"alice","token":"tok-APPAUTH-77"}`, "the name and the token TOK-APPAUTH-77 of alice", "the name and the token (not shown) of (not shown)"},
		{"the connection was refused", "the connection was refused", "(not shown)"},
	} {
		if got := hides(tc.secret, tc.msg).hideSecrets(tc.msg); got != tc.want {
			t.Errorf("secret %q in %q: %q, want %q", tc.secret, tc.msg, got, tc.want)
		}
	}
}

// A typed name that holds a secret is not named back.
func TestUnknownCommandHoldingASecret(t *testing.T) {
	t.Parallel()
	s := &seen{secrets: []string{"hunter-two-77"}, words: []string{"my-hunter-two-77"}}
	if s.known("my-hunter-two-77", nil, nil, nil).mayEcho("my-hunter-two-77", 1) {
		t.Error("a word with a secret in it is named back")
	}
}

// A large message and a large secret, and an answer of many values, take
// a moment, not minutes: the bound is far above what it takes (under a
// second, see BenchmarkHide; 13 with -race on a small shared machine) and
// far below a search of each value in each form.
func TestHideIsFast(t *testing.T) {
	t.Parallel()
	const size, values = 1 << 18, 20000
	secret, msg := noise(1, size), noise(2, size)
	at := len(msg) / 2
	msg = msg[:at] + " " + secret[1000:1040] + " " + msg[at:]
	s := &seen{secrets: []string{secret}}
	many := make([]any, values)
	for i := range many {
		many[i] = noise(int64(i), 20)
	}
	s.answers = []any{map[string]any{"x": many}}
	start := time.Now()
	got := s.known(msg, nil, nil, nil).scrub(msg)
	if took := time.Since(start); took > time.Minute {
		t.Errorf("took %s", took)
	}
	if strings.Contains(got, secret[1000:1040]) || !strings.Contains(got, notShown) {
		t.Error("the piece of the secret shows")
	}
}

// noise is n printable characters.
func noise(seed int64, n int) string {
	rnd := rand.New(rand.NewSource(seed))
	b := make([]byte, n)
	for i := range b {
		b[i] = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 .-"[rnd.Intn(65)]
	}
	return string(b)
}

func BenchmarkHide(b *testing.B) {
	for name, tc := range map[string]struct{ secret, msg int }{
		"a line":                      {40, 200},
		"1 MB message":                {40, 1 << 20},
		"1 MB secret":                 {1 << 20, 200},
		"1 MB message and 1MB secret": {1 << 20, 1 << 20},
	} {
		b.Run(name, func(b *testing.B) {
			secret, msg := noise(1, tc.secret), noise(2, tc.msg)
			for range b.N {
				hides(secret, msg).scrub(msg)
			}
		})
	}
}
