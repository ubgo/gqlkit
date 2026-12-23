package commands

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What a handler prints of an answer it holds (c.Print of Result.Raw, of a
// value decoded from it, of one field). c.Print masks such a value by field
// name, and the name says nothing when the secret is the whole answer or an
// object the field was in. So the run remembers the answers a call got, and
// what is printed is compared with the parts of them the request's document
// marks secret:
//
//   - an answer's own bytes are masked at the command's secret paths, as
//     c.Print of the Result is;
//   - an object or a list equal to one in a secret is masked whole;
//   - a text or number is masked under the field name it had there, and
//     under any other one when it cannot be mistaken (tellsAlone).
//
// A value the run also holds in the open (typed, sent, in an open part of
// an answer) is no secret. True, false, null and "" never are, alone.

// heldAnswer is the data of one answer and the call that got it.
type heldAnswer struct {
	call *call
	data json.RawMessage
}

// heldAnswers are the answers of a run and the secrets read from them.
type heldAnswers struct {
	// mu guards the fields: a handler's goroutines call and print at once.
	mu   sync.Mutex
	list []heldAnswer
	held *heldSecrets
}

func (a *heldAnswers) add(h heldAnswer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.list = append(a.list, h)
}

// heldSecrets are the secret parts of a run's answers.
type heldSecrets struct {
	// whole are the secret objects and lists, and those in them; alone the
	// plain values that are a secret answer or field themselves; fields
	// the plain values in a secret by the field each was in (fieldKey);
	// far the ones masked under any name. All by output.SameText.
	whole, alone, fields, far map[string]bool
	// open are the plain values the run holds in the open.
	open map[string]bool
	// roots are the answers with secret paths, by the text of each.
	roots map[string]*commandspec.Command
	mask  string
	// answers and typed are how many answers and secret arguments the run
	// had when this was read: one more, and it is read again.
	answers, typed int
}

// heldSecrets reads the secret parts of every answer so far. What it gives
// is only read after.
func (inv *invocation) heldSecrets() *heldSecrets {
	a := &inv.answers
	a.mu.Lock()
	defer a.mu.Unlock()
	secrets := inv.seen.allSecrets()
	if h := a.held; h != nil && h.answers == len(a.list) && h.typed == len(secrets) {
		return h
	}
	h := &heldSecrets{whole: map[string]bool{}, alone: map[string]bool{}, fields: map[string]bool{}, far: map[string]bool{}, open: map[string]bool{}, roots: map[string]*commandspec.Command{}, mask: inv.list.Secrets.Mask, answers: len(a.list), typed: len(secrets)}
	a.held = h
	if len(a.list) == 0 || len(inv.list.Secrets.Fields) == 0 {
		return h
	}
	hidden := map[string]bool{}
	for _, s := range secrets {
		secretTexts(s, func(x string) { hidden[x] = true })
	}
	show := func(s string) {
		if !hidden[s] {
			h.open[output.SameText(s)], h.open[output.SameText(json.Number(s))] = true, true
		}
	}
	for _, w := range inv.seen.argvValues() {
		show(w)
		for _, p := range strings.Split(w, ",") {
			show(p)
		}
	}
	for _, got := range a.list {
		walkLeaves(plainAnswer(got.call.vars), show)
		v, err := output.Decode(got.data)
		if err != nil {
			continue
		}
		if root, ok := v.(*output.Object); ok && got.call.asked != nil && len(got.call.asked.SecretPaths) > 0 {
			h.roots[output.SameText(output.Exact(root.Values[got.call.field]))] = got.call.asked
		}
		// What is left of the answer without its secrets is open.
		walkLeaves(output.Exact(inv.replaceSecrets(got.call, v, func(x any) any { h.add(x); return nil })), show)
	}
	return h
}

// replaceSecrets replaces the secrets of a call's data object: at the paths
// of the command whose answer it is, else (--select, a document of the
// app's, a field a hook added) by name.
func (inv *invocation) replaceSecrets(c *call, v any, fn func(any) any) any {
	root, ok := v.(*output.Object)
	if ok && c.asked != nil {
		if x, there := root.Get(c.field); there {
			root.Set(c.field, output.ReplaceWhen(x, c.asked.SecretPaths, c.asked.SecretWhen, fn))
		}
	}
	if !c.own || inv.did.hooked.Load() {
		keys, when := inv.secretKeys(inv.list.Secrets.Fields)
		output.ReplaceKeysWhen(v, keys, when, fn)
	}
	return v
}

// add records a secret and all that is in it.
func (h *heldSecrets) add(secret any) {
	v := output.Exact(secret)
	if text, plain := plainText(v); plain {
		if text != "" {
			h.alone[output.SameText(v)] = true
			h.far[output.SameText(v)] = h.far[output.SameText(v)] || tellsAlone(v, true)
		}
		return
	}
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch t := v.(type) {
		case map[string]any:
			h.whole[output.SameText(v)] = true
			for k, x := range t {
				walk(x, k)
			}
		case []any:
			h.whole[output.SameText(v)] = true
			for _, x := range t {
				walk(x, key)
			}
		default:
			if text, plain := plainText(v); plain && text != "" {
				h.fields[fieldKey(key, v)] = true
				h.far[output.SameText(v)] = h.far[output.SameText(v)] || tellsAlone(v, false)
			}
		}
	}
	walk(v, "")
}

// masked is v (a value in the field key, "" for the printed value itself)
// with every secret part masked.
func (h *heldSecrets) masked(v any, key string) any {
	switch t := v.(type) {
	case *output.Object:
		if h.isWhole(v) {
			return h.mask
		}
		for _, k := range t.Keys {
			t.Values[k] = h.masked(t.Values[k], k)
		}
	case []any:
		whole := h.isWhole(v)
		for i, x := range t {
			switch {
			case whole && x != nil:
				t[i] = h.mask
			default:
				t[i] = h.masked(x, key)
			}
		}
	default:
		same := output.SameText(v)
		text, plain := plainText(v)
		if plain && text != "" && !h.open[same] && (h.far[same] || h.fields[fieldKey(key, v)] || key == "" && h.alone[same]) {
			return h.mask
		}
	}
	return v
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
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		default:
			text, plain := plainText(v)
			tells = tells || plain && text != "" && !h.open[output.SameText(v)]
		}
	}
	walk(x)
	return tells
}

// maskHeld masks what a handler prints (data, in place) of the answers the
// run holds. raw: it is JSON text, which may be an answer's own bytes.
func (inv *invocation) maskHeld(data any, raw bool) any {
	h := inv.heldSecrets()
	if raw && len(h.roots) > 0 {
		if c := h.roots[output.SameText(output.Exact(data))]; c != nil {
			data = inv.maskPaths(c, data)
		}
	}
	return h.masked(data, "")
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

// fieldKey is a plain value under a field's name, in any case.
func fieldKey(key string, v any) string { return output.Fold(key) + "\x00" + output.SameText(v) }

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
// digits or more. One word of letters up to 15 long counts only when the
// field itself is the secret (direct), not when it was in one.
func tellsAlone(v any, direct bool) bool {
	text, _ := plainText(v)
	if _, number := v.(json.Number); number {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, text)
		return len(digits) >= minFarDigits
	}
	n := utf8.RuneCountInString(strings.TrimSpace(text))
	return n >= minFarText && (direct || n > maxPlainWord || !plainWord.MatchString(text))
}
