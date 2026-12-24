package commands

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What a handler prints of an answer it holds (c.Print of Result.Raw, of a
// value decoded from it, of one field). c.Print masks such a value by field
// name, and the name says nothing when the secret is the whole answer or an
// object the field was in. So the run remembers the answers a call got, and
// what is printed is compared with the parts of them the request's document
// marks secret (heldSecrets, held.go):
//
//   - an answer's own bytes are masked at the command's secret paths, as
//     c.Print of the Result is;
//   - an object or a list equal to one in a secret is masked whole;
//   - a text or number is masked under the field name it had there, and
//     under any other one, or as a key, when it cannot be mistaken
//     (tellsAlone).
//
// A value the run also holds in the open (typed, sent, in an open part of
// an answer) is no secret. True, false, null and "" never are, alone.

// masked is v (a value in the field key, "" for the printed value itself)
// with every secret part masked; names are the keys that are field names.
func (h *heldSecrets) masked(v any, key string, names func(string) bool) any {
	switch t := v.(type) {
	case *output.Object:
		if h.isWhole(v) {
			return h.mask
		}
		h.maskKeys(t, names)
		for _, k := range t.Keys {
			t.Values[k] = h.masked(t.Values[k], k, names)
		}
	case []any:
		whole := h.isWhole(v)
		for i, x := range t {
			switch {
			case whole && x != nil:
				t[i] = h.mask
			default:
				t[i] = h.masked(x, key, names)
			}
		}
	default:
		if text, plain := plainText(v); plain && text != "" && h.isSecret(v, key) {
			return h.mask
		}
	}
	return v
}

// isSecret reports whether a plain value under the field key ("" for the
// printed value itself) is one of a secret.
func (h *heldSecrets) isSecret(v any, key string) bool {
	if h.isOpen(v) {
		return false
	}
	for _, k := range plainKeys(v) {
		if h.far[k] || h.fields[fieldKey(key, k)] || key == "" && h.alone[k] {
			return true
		}
	}
	return false
}

// maskKeys masks each key of o that is a secret known under any name. Every
// one stays a key of its own: the mask, then the mask with :2, :3...
func (h *heldSecrets) maskKeys(o *output.Object, names func(string) bool) {
	maskKeysOf(o, h.mask, func(k string) bool { return h.isFar(k) && !h.isOpen(k) && !names(k) })
}

// maskKeysOf masks the keys of o that secret reports.
func maskKeysOf(o *output.Object, mask string, secret func(key string) bool) {
	n := 0
	for i, k := range o.Keys {
		if !secret(k) {
			continue
		}
		masked, taken := "", true
		for taken {
			n++
			if masked = mask; n > 1 {
				masked = fmt.Sprintf("%s:%d", mask, n)
			}
			_, taken = o.Values[masked]
		}
		o.RenameAt(i, masked)
	}
}

// isWhole reports whether an object or a list is one of a secret's, by a
// text or number in it that the run does not hold in the open: an object
// of flags alone could be anybody's.
func (h *heldSecrets) isWhole(v any) bool {
	if len(h.whole) == 0 {
		return false
	}
	x := output.Exact(v)
	if !h.whole[output.SameText(x)] {
		return false
	}
	tells := false
	walkPlain(x, "", func(v any, _ string) { tells = tells || !h.isOpen(v) }, nil)
	return tells
}

// heldRoots are the commands that data is the whole answer of, of those the
// run holds: it prints as c.Print of that Result does. pages are those that
// data is the collected items of; nil where the answer of another command
// has the same text, since a secret of either is one.
func (inv *invocation) heldRoots(data any) (own []*commandspec.Command, pages []keptPage) {
	h, done := inv.heldSecrets(nil)
	defer done()
	if len(h.roots) == 0 {
		return nil, nil
	}
	text := output.SameText(output.Exact(data))
	own = slices.Clone(h.roots[text])
	all := inv.answers.collectedAs(text)
	if len(all) == 0 {
		return own, nil
	}
	c := all[0].command
	other := func(o *commandspec.Command) bool { return o != c }
	if slices.ContainsFunc(own, other) || slices.ContainsFunc(all, func(r *Result) bool { return other(r.command) }) {
		return nil, nil
	}
	return []*commandspec.Command{c}, all[0].pages
}

// maskHeld masks what a handler prints (data, in place) of the secrets of
// the answers the run holds.
func (inv *invocation) maskHeld(data any) any {
	h, done := inv.heldSecrets(nil)
	defer done()
	return h.masked(data, "", inv.fieldNames())
}

// fieldNames tells the names of fields and arguments (pathNames), which are
// no secret as a key, though a secret may be the same word. They are read
// when first asked for.
func (inv *invocation) fieldNames() func(string) bool {
	var names map[string]bool
	return func(key string) bool {
		if names == nil {
			names = inv.pathNames()
		}
		return names[key]
	}
}

// walkPlain calls fn with every text and number in v that is not "", and
// the field each is in (key for v itself), and whole, when not nil, with
// every object and list.
func walkPlain(v any, key string, fn func(v any, key string), whole func(v any)) {
	switch t := v.(type) {
	case map[string]any:
		if whole != nil {
			whole(v)
		}
		for k, x := range t {
			walkPlain(x, k, fn, whole)
		}
	case []any:
		if whole != nil {
			whole(v)
		}
		for _, x := range t {
			walkPlain(x, key, fn, whole)
		}
	default:
		if text, plain := plainText(v); plain && text != "" {
			fn(v, key)
		}
	}
}

// plainText is the text of a string or a number; plain is false for
// anything else.
func plainText(v any) (text string, plain bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	}
	return "", false
}

// plainKeys are what a plain value is compared by: a text as it is, a time
// in any zone, a number whatever it is written as, in a text too.
func plainKeys(v any) []string {
	text, _ := plainText(v)
	var keys []string
	if _, isText := v.(string); isText {
		keys = append(keys, output.SameText(v))
	}
	if key, ok := output.NumberKey(text); ok {
		keys = append(keys, key)
	}
	return keys
}

// secretKey is one key a plain value of a secret is found by. far: under
// any field name.
type secretKey struct {
	key string
	far bool
}

// secretKeysOf are the keys of a plain value of a secret: plainKeys, and
// those of every number a Go program makes of it. direct as tellsAlone
// takes it.
func secretKeysOf(v any, direct bool) []secretKey {
	text, _ := plainText(v)
	var keys []secretKey
	if _, isText := v.(string); isText {
		keys = append(keys, secretKey{output.SameText(v), tellsAlone(v, direct)})
	}
	for _, said := range output.NumberSpellings(text) {
		key, _ := output.NumberKey(said.Text)
		keys = append(keys, secretKey{key, numberTells(text, said, minFarDigits)})
	}
	return keys
}

// fieldKey is a key of a plain value under a field's name, in any case.
func fieldKey(field, key string) string { return output.Fold(field) + "\x00" + key }

// The shortest text and number looked for under any name, and the longest
// single word that is not: ACTIVE in a secret object is a word the app may
// print of its own.
const (
	minFarText   = 4
	minFarDigits = 6
	maxPlainWord = 15
)

// plainWord is one word of letters.
var plainWord = regexp.MustCompile(`^[\p{L}_]+$`)

// tellsAlone reports whether a plain value of a secret is known again
// under any field name: a text of 4 characters or more, a number of 6
// digits or more, however it is written. One word of letters up to 15 long counts only when the
// field itself is the secret (direct), not when it was in one.
func tellsAlone(v any, direct bool) bool {
	text, _ := plainText(v)
	if _, number := v.(json.Number); number {
		return output.Digits(text) >= minFarDigits
	}
	n := utf8.RuneCountInString(strings.TrimSpace(text))
	return n >= minFarText && (direct || n > maxPlainWord || !plainWord.MatchString(text))
}
