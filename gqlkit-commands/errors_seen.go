package commands

import (
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// The error stage's record of a run's values (see errors.go for its
// contract): what the run saw, which of it is secret, and the scrub that
// keeps all of it out of an error line.

// seen is every value a run took in or got back, which no error line may
// repeat: the argv words, what stdin, a file or a prompt gave, the values
// the run knows as secret, and the answers (variables sent, data got back
// or printed). The answers are walked only when an error needs it.
type seen struct {
	// mu guards every field: the goroutines of a handler write them, and
	// an error or an after hook reads them.
	mu      sync.Mutex
	words   []string
	texts   []string
	secrets []string
	// isSecret has each of secrets: an input may hold very many.
	isSecret map[string]bool
	answers  []any
	// docs are the documents sent, whose field names an error's path
	// repeats.
	docs docSet
	// path is the commands the argv words named, root first (Run sets it
	// before the error line): those words are names, not values.
	path []*cobra.Command
	// carried are the credentials of the requests sent.
	carried carried
}

// ran sets the path of the command the argv words named.
func (s *seen) ran(cmd *cobra.Command) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := cmd; c != nil; c = c.Parent() {
		s.path = append([]*cobra.Command{c}, s.path...)
	}
}

// secret records a value the run knows as secret (a secret argument read
// from stdin or a prompt, a secret field of the variables).
func (s *seen) secret(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isSecret[v] {
		return
	}
	if s.isSecret == nil {
		s.isSecret = map[string]bool{}
	}
	s.isSecret[v] = true
	s.secrets = append(s.secrets, v)
}

// text records what stdin, a file or a prompt gave.
func (s *seen) text(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.texts = append(s.texts, v)
}

// answer records a value sent, got back or printed. It is read later, and
// by another goroutine: what the app may still change is given as a copy.
func (s *seen) answer(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, v)
}

// secretsAfter are the values the run knows as secret, from the n-th on.
func (s *seen) secretsAfter(n int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secrets[n:len(s.secrets):len(s.secrets)]
}

// secretVars records the values of a call's secret variables (names as
// hideVars takes them: "value", "input.creds.token"), at any depth and
// in every item of a list on the way.
func (s *seen) secretVars(vars map[string]any, names map[string]bool) {
	if len(names) == 0 {
		return
	}
	plain := jsonValue(vars)
	for name := range names {
		leavesAt(plain, strings.Split(name, "."), func(v string) { s.secret(v) })
	}
}

// leavesAt calls fn with every leaf under path in v, going into every
// item of a list met on the way.
func leavesAt(v any, path []string, fn func(string)) {
	if items, ok := v.([]any); ok {
		for _, x := range items {
			leavesAt(x, path, fn)
		}
		return
	}
	if len(path) == 0 {
		walkLeaves(v, fn)
		return
	}
	if obj, ok := v.(map[string]any); ok {
		for _, k := range output.KeysNamed(obj, path[0]) {
			leavesAt(obj[k], path[1:], fn)
		}
	}
}

// minPiece is the shortest piece of a word or a text that is replaced on
// its own: shorter ones ("a", "x") are replaced only as a whole value.
const minPiece = 3

// minSecretRun is the shortest secret replaced wherever it stands, inside
// a longer word too; a shorter one is replaced where it stands as a word.
const minSecretRun = 4

// pieces are the pieces of a word or a text a message may quote alone: a
// flag's value after =, the words of a quoted phrase, the items of a list,
// the strings of a JSON text. They are cut from v one at a time, since a
// text may be a whole file.
func pieces(v string) iter.Seq[string] {
	return strings.FieldsFuncSeq(v, func(r rune) bool { return strings.ContainsRune(" \t\n\f\r=,;:\"'{}[]()<>/@?&#", r) })
}

// bigText is the length from which a secret text is kept once, without the
// spaces around it, not as it came too.
const bigText = 1 << 16

// known is what an error line may not repeat: the secrets, found in every
// encoding and cut short (hider), and every other value of the run, found
// as written, JSON-escaped and URL-encoded. counts and elsewhere decide
// which typed name may be named back.
type known struct {
	secrets *hider
	other   []string
	// counts is how often each argv value (and piece) was given.
	counts map[string]int
	// elsewhere is every value of stdin, files, prompts, secrets and
	// answers.
	elsewhere map[string]bool
	// values is every value and piece of one, argv's included.
	values map[string]bool
}

// runValues are the values of a run that a text may hold (may), by where
// they came from: secret and the pieces of one, typed (argv) and rest
// (stdin, files, prompts, answers). The input and the answers may be big, a
// message seldom is.
type runValues struct {
	may                        func(v string) bool
	secret, parts, typed, rest map[string]bool
	numbers                    []string // NumberKeys of secret ones
	work                       *effort
}

func (r *runValues) keep(set map[string]bool, v string) {
	if r.may(v) {
		set[v] = true
	}
}

func (r *runValues) pieces(set map[string]bool, v string) {
	for p := range pieces(v) {
		if len(p) >= minPiece {
			r.keep(set, p)
		}
	}
}

// add keeps v and its pieces in set.
func (r *runValues) add(set map[string]bool, v string) {
	r.work.spend(len(v))
	if trimmed := strings.TrimSpace(v); trimmed != "" {
		r.keep(set, v)
		r.keep(set, trimmed)
		r.pieces(set, v)
	}
}

// addSecret keeps a secret whatever the text holds: a cut or an encoding
// of one is one too.
func (r *runValues) addSecret(v string) {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return
	}
	if len(v) < bigText {
		r.secret[v] = true
	}
	r.secret[trimmed] = true
	for _, said := range toldSpellings(trimmed) {
		key, _ := output.NumberKey(said)
		r.numbers = append(r.numbers, key)
		for _, way := range output.NumberTexts(said) {
			r.secret[way] = true
		}
	}
	r.pieces(r.parts, v)
}

// known collects the values of the run that text, what the error line says
// in words not the runner's own, may hold. secretKeys are the answer keys
// that hold secret fields: every value under one is a secret. names are
// the output format names the list defines: an argv value that is one (-o
// shell) names a format of the list, not a person's data, so the list's
// own text that names it stays whole. work may end it (unlessStopped).
func (s *seen) known(text string, secretKeys, names map[string]bool, work *effort) known {
	return s.judged(text, false, secretKeys, names, work)
}

// judged is known; quotes says that text may quote the answers, but for their
// secrets (verdict).
func (s *seen) judged(text string, quotes bool, secretKeys, names map[string]bool, work *effort) known {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := known{counts: map[string]int{}, elsewhere: map[string]bool{}}
	r := &runValues{may: quotable(text), work: work, secret: map[string]bool{}, parts: map[string]bool{}, typed: map[string]bool{}, rest: map[string]bool{}}
	for _, v := range s.secrets {
		if strings.TrimSpace(v) == "" {
			continue
		}
		r.keep(r.parts, strings.TrimSpace(v)) // a JSON text whole, too
		secretTexts(v, r.addSecret)
	}
	for _, v := range s.carried.all() {
		r.secret[v] = true // a part of a URL or a header is no secret alone
	}
	for _, v := range s.argvValues() {
		if names[v] {
			continue
		}
		counted := map[string]bool{v: true}
		for p := range pieces(v) {
			counted[p] = true
		}
		for p := range counted {
			k.counts[p]++
		}
		r.add(r.typed, v)
	}
	for _, t := range s.texts {
		r.add(r.rest, t)
	}
	for _, a := range s.answers {
		v := plainAnswer(a)
		if !quotes {
			walkLeaves(v, func(x string) { r.add(r.rest, x) })
		}
		secretLeaves(v, secretKeys, false, r.addSecret)
	}
	for _, set := range []map[string]bool{r.secret, r.parts, r.rest} {
		maps.Copy(k.elsewhere, set)
	}
	k.values = maps.Clone(k.elsewhere)
	maps.Copy(k.values, r.typed)
	k.secrets = newHider(r.secret, r.parts, work)
	for _, key := range r.numbers {
		k.secrets.number(key)
	}
	for v := range k.values {
		if v != "" && !r.secret[v] && !r.parts[v] {
			k.other = append(k.other, v)
		}
	}
	return k
}

// argvValues are the argv words that are values: every word but the
// command path's names and flag names, the value of --flag=VALUE (and of
// a flag and its value pasted as one word), the rest of a short cluster,
// and every word after "--".
func (s *seen) argvValues() []string {
	var levels []*cobra.Command
	if len(s.path) > 1 {
		levels = s.path[1:]
	}
	var out []string
	next, rest := 0, false
	for _, w := range s.words {
		switch {
		case rest:
			out = append(out, w)
		case w == "--":
			rest = true
		case strings.HasPrefix(w, "-") && len(w) > 1:
			name := strings.TrimLeft(w, "-")
			if cut := strings.IndexAny(name, " \t\n\r="); cut >= 0 {
				out = append(out, name[cut+1:])
				name = name[:cut]
			}
			if !strings.HasPrefix(w, "--") && len(name) > 1 {
				out = append(out, name[1:]) // -xVALUE
			}
			if !commandWordShape.MatchString(name) && !shortNameShape.MatchString(name) {
				out = append(out, name) // a value pasted where a flag goes
			}
		case next < len(levels) && namedBy(levels[next], w):
			next++
		default:
			out = append(out, w)
		}
	}
	return out
}

// namedBy reports whether word is c's name or one of its aliases.
func namedBy(c *cobra.Command, word string) bool {
	return c.Name() == word || slices.Contains(c.Aliases, word)
}

// mayEcho reports whether a word a person typed where a name goes (an
// unknown command, flag or help topic) may be named back: it was not also
// given as a value (a flag's value, an argument) beyond own times (1 for a
// word that stands where an argument would, 0 for a flag's name), and no
// input, secret or answer holds it. Its part checks its shape.
func (k known) mayEcho(word string, own int) bool {
	return word != "" && k.counts[word] <= own && !k.elsewhere[word] && k.hideSecrets(word) == word
}

// secretTexts calls fn with the secrets of one secret value: the values of
// a JSON object or list (its field names are no secrets), else the text.
func secretTexts(v string, fn func(string)) {
	if strings.ContainsAny(v, "{[") && json.Valid([]byte(v)) {
		walkLeaves(plainAnswer(json.RawMessage(v)), fn)
		return
	}
	fn(v)
}

// plainAnswer is an answer as plain JSON values (a Go value a handler
// printed is marshalled first); nil when it is not JSON.
func plainAnswer(a any) any {
	if m, ok := a.(map[string]any); ok {
		return m
	}
	raw, ok := a.(json.RawMessage)
	if !ok {
		raw, _ = output.Marshal(a)
	}
	v, err := decodeJSON(raw)
	if err != nil {
		return nil
	}
	return v
}

// secretLeaves calls fn with every leaf of v under a key in keys (folded
// names, output.Fold; under
// says v is already under one).
func secretLeaves(v any, keys map[string]bool, under bool, fn func(string)) {
	switch x := v.(type) {
	case map[string]any:
		for key, e := range x {
			secretLeaves(e, keys, under || keys[output.Fold(key)], fn)
		}
	case []any:
		for _, e := range x {
			secretLeaves(e, keys, under, fn)
		}
	default:
		if under {
			walkLeaves(x, fn)
		}
	}
}

// valueForms are the forms a message may quote a value in: as given,
// JSON-escaped (once and twice, with and without HTML escapes),
// URL-encoded, Go-quoted.
func valueForms(v string) []string {
	if plainForm(v) {
		return []string{v}
	}
	once := jsonText(v, false)
	forms := []string{v, once, jsonText(v, true), jsonText(once, false), asciiJSON(once, "%04x"), asciiJSON(once, "%04X"), url.QueryEscape(v), url.PathEscape(v), goQuoted(v)}
	slices.Sort(forms)
	return slices.Compact(forms)
}

// plainForm reports whether every form of v is v itself: letters, digits
// and what neither JSON nor a URL escapes.
func plainForm(v string) bool {
	for i := range len(v) {
		if c := v[i]; c >= utf8.RuneSelf || !wordByte(v, i) && c != '-' && c != '.' && c != '~' {
			return false
		}
	}
	return true
}

// goQuoted is v as strconv.Quote writes it, without the quotes: control
// and non-printing characters escaped (a\x1b[31m).
func goQuoted(v string) string { q := strconv.Quote(v); return q[1 : len(q)-1] }

// jsonText is v as it stands inside a JSON string.
func jsonText(v string, html bool) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(html)
	_ = enc.Encode(v)
	s := strings.TrimSpace(b.String())
	return s[1 : len(s)-1]
}

// asciiJSON is JSON string text with every non-ASCII character as \uXXXX
// (a surrogate pair above U+FFFF), hex digits in the case of hex, as many
// servers write it.
func asciiJSON(s, hex string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		case r > 0xFFFF:
			r1, r2 := utf16.EncodeRune(r)
			_, _ = fmt.Fprintf(&b, `\u`+hex+`\u`+hex, r1, r2)
		default:
			_, _ = fmt.Fprintf(&b, `\u`+hex, r)
		}
	}
	return b.String()
}

// walkLeaves calls fn with the text of every string and number in v.
func walkLeaves(v any, fn func(string)) {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			walkLeaves(e, fn)
		}
	case []any:
		for _, e := range x {
			walkLeaves(e, fn)
		}
	case string:
		fn(x)
	case json.Number:
		fn(x.String())
	case float64:
		fn(strconv.FormatFloat(x, 'f', -1, 64))
	case int64:
		fn(strconv.FormatInt(x, 10))
	case int:
		fn(strconv.Itoa(x))
	case *big.Int: // a whole number past int64 (output.Plain)
		fn(x.String())
	}
}
