package commands

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The error stage's scrub: how a message, a code and a path are written
// without a value of the run (known, collected in errors_seen.go).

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
