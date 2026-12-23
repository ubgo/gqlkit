package commands

import (
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The error stage's record of a run's values (see errors.go for its
// contract): what the run saw, which of it is secret, and the scrub that
// keeps all of it out of an error line.

// seen is every value a run took in or got back, which no error line may
// repeat: the argv words, what stdin, a file or a prompt gave, the values
// the run knows as secret, and the answers (variables sent, data got back
// or printed). The answers are walked only when an error needs it.
type seen struct {
	words   []string
	texts   []string
	secrets []string
	answers []any
	// docs are the documents sent, whose field names an error's path
	// repeats.
	docs []string
	// path is the commands the argv words named, root first (Run sets it
	// before the error line): those words are names, not values.
	path []*cobra.Command
	// carried are the credentials of the requests sent.
	carried carried
}

// ran sets the path of the command the argv words named.
func (s *seen) ran(cmd *cobra.Command) {
	for c := cmd; c != nil; c = c.Parent() {
		s.path = append([]*cobra.Command{c}, s.path...)
	}
}

// secret records a value the run knows as secret (a secret argument read
// from stdin or a prompt, a secret field of the variables).
func (s *seen) secret(v string) { s.secrets = append(s.secrets, v) }

// secretVars records the values of a call's secret variables (names as
// redactVars takes them: "value", "input.creds.token"), at any depth and
// in every item of a list on the way.
func (s *seen) secretVars(vars map[string]any, names map[string]bool) {
	for name := range names {
		leavesAt(vars, strings.Split(name, "."), func(v string) { s.secret(v) })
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
		leavesAt(obj[path[0]], path[1:], fn)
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
	r.pieces(r.parts, v)
}

// known collects the values of the run that text, what the error line says
// in words not the runner's own, may hold. secretKeys are the answer keys
// that hold secret fields: every value under one is a secret. names are
// the output format names the list defines: an argv value that is one (-o
// shell) names a format of the list, not a person's data, so the list's
// own text that names it stays whole.
func (s *seen) known(text string, secretKeys, names map[string]bool) known {
	k := known{counts: map[string]int{}, elsewhere: map[string]bool{}}
	r := &runValues{may: quotable(text), secret: map[string]bool{}, parts: map[string]bool{}, typed: map[string]bool{}, rest: map[string]bool{}}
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
		walkLeaves(v, func(x string) { r.add(r.rest, x) })
		secretLeaves(v, secretKeys, false, r.addSecret)
	}
	for _, set := range []map[string]bool{r.secret, r.parts, r.rest} {
		maps.Copy(k.elsewhere, set)
	}
	k.values = maps.Clone(k.elsewhere)
	maps.Copy(k.values, r.typed)
	k.secrets = newHider(r.secret, r.parts)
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
		raw, _ = json.Marshal(a)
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
	once := jsonText(v, false)
	forms := []string{v, once, jsonText(v, true), jsonText(once, false), asciiJSON(once, "%04x"), asciiJSON(once, "%04X"), url.QueryEscape(v), url.PathEscape(v), goQuoted(v)}
	slices.Sort(forms)
	return slices.Compact(forms)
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
	}
}

// notShown stands for a value an error line leaves out.
const notShown = "(not shown)"

// say is a message with every foreign part cleaned and each typed name
// that may not be named back replaced by its withheld form; the runner's
// own words and names are as they are.
func (k known) say(t text) string {
	parts := slices.Clone(t.parts)
	for i, p := range parts {
		switch p := p.(type) {
		case foreignPart:
			parts[i] = specText(p.cleaned(k))
		case typedName:
			if slices.ContainsFunc(p.typedWords(), func(w string) bool { return !k.mayEcho(w, p.asValue()) }) {
				parts[i] = p.withheld()
			}
		}
	}
	return compose(t.format, parts)
}

// scrub is foreign text without a value of the run: every secret is
// replaced wherever it stands (hider), then every other value where it
// stands as a word of its own: a value inside a longer run of letters and
// digits is left, so a short value never cuts a word of the message. What
// a replacement wrote is never searched again.
func (k known) scrub(msg string) string {
	parts := strings.Split(k.hideSecrets(msg), notShown)
	for i, p := range parts {
		parts[i] = cutSpans(p, exactSpans(p, k.other, false))
	}
	return strings.Join(parts, notShown)
}

// hideSecrets is msg without a secret of the run.
func (k known) hideSecrets(msg string) string {
	return k.secrets.hide(msg)
}

// tokenShape is a text that is one token: a code, a field name, an id, a
// host name.
var tokenShape = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// token is foreign text that is one token, or should be. It is judged
// whole: a value that is only a part of it ("order" in "order.locked",
// "1" in "127.0.0.1") leaves it readable, one that is all of it hides it.
// Anything of another shape is scrubbed as a message is.
func (k known) token(s string) string {
	if !tokenShape.MatchString(s) {
		return k.scrub(s)
	}
	if k.values[s] {
		return notShown
	}
	return k.hideSecrets(s)
}

// code is an error's code: a name (codeNames) as it is, any other text of
// a code's shape without a secret (a script branches on it, so a word a
// person also typed, as in --code LOCKED, stays), and one of another
// shape scrubbed as a message is.
func (k known) code(code string, names map[string]bool) string {
	switch {
	case names[code]:
		return code
	case tokenShape.MatchString(code):
		return k.hideSecrets(code)
	}
	return k.scrub(code)
}

// path is an error's path: field names and list indexes as they are, any
// other text as a token, and anything a path should not hold (an object)
// as its JSON, scrubbed.
func (k known) path(path []any, names map[string]bool) []any {
	if path == nil {
		return nil
	}
	out := make([]any, len(path))
	for i, p := range path {
		switch v := p.(type) {
		case nil, bool:
			out[i] = v
		case string:
			if out[i] = v; !names[v] {
				out[i] = k.token(v)
			}
		case float64, json.Number, int:
			if out[i] = v; !k.index(textOf(v)) {
				out[i] = notShown
			}
		default:
			out[i] = k.scrub(pathText(v))
		}
	}
	return out
}

// pathText is one step of an error's path as text.
func pathText(p any) string {
	switch p.(type) {
	case nil, bool:
		return ""
	case string, float64, json.Number, int:
		return textOf(p)
	}
	b, _ := json.Marshal(p)
	return string(b)
}

// index reports whether a number of a path may show: a list index, or any
// number that is no value of the run; a secret one never.
func (k known) index(n string) bool {
	if k.hideSecrets(n) != n && len(n) >= minSecretRun {
		return false
	}
	return listIndex.MatchString(n) || !k.values[n]
}

// listIndex is a list index as JSON writes it.
var listIndex = regexp.MustCompile(`^[0-9]{1,9}$`)

// wordByte reports whether s[i] is a letter, a digit, an underscore or
// part of a non-ASCII letter; out of range is not.
func wordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// typedName is a part that names back what a person typed where a name
// goes: its words, and what the message says when one may not be shown.
type typedName interface {
	part
	typedWords() []string
	// asValue is how often the word itself stands among the argv values
	// (1 where an argument would stand, 0 for a flag's name).
	asValue() int
	withheld() part
}

// formatNames are the output format names the list defines, the built-in
// ones and every command's own.
func (inv *invocation) formatNames() map[string]bool {
	if inv.list == nil {
		return nil
	}
	names := map[string]bool{}
	for _, n := range commandspec.FormatNames(inv.list, nil) {
		names[n] = true
	}
	for _, c := range inv.list.Commands {
		if c.Output == nil {
			continue
		}
		for _, n := range c.Output.Formats {
			names[n] = true
		}
		for n := range c.Output.Define {
			names[n] = true
		}
	}
	return names
}

// secretAnswerKeys are the answer keys whose values are secret: every
// field of List.Secrets by name, aliases followed, whatever its condition.
func (inv *invocation) secretAnswerKeys() map[string]bool {
	if inv.list == nil {
		return nil
	}
	keys, _ := inv.secretKeys(inv.list.Secrets.Fields)
	return keys
}
