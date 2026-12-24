package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// What an after hook without NeedsSecrets sees of an answer: no secret,
// as in the variables. A hook may change the data, so each secret value is
// replaced by a mark of its own, [redacted:1], and put back wherever the
// hook left the mark.

// hiddenAnswer is an answer's data with its secrets replaced.
type hiddenAnswer struct {
	// shown is what the hook sees; given is the answer.
	shown, given json.RawMessage
	// values are the secrets by the mark that stands for each.
	values map[string]any
}

// hideAnswer hides the secrets of an answer: the secret fields the output
// masks (at the command's secret paths for its own document, by name for
// any other, with their conditions), whether or not this command shows
// them, and every text, number and object key that holds one of those
// values or a secret the run knows (heldSecrets). Data that is not JSON is
// left to the runner's own error, and shown only when it holds none.
func (inv *invocation) hideAnswer(c *call, data json.RawMessage, work *effort) hiddenAnswer {
	h := hiddenAnswer{shown: data, given: data, values: map[string]any{}}
	work.spend(len(data))
	v, err := output.Decode(data)
	if err != nil {
		h.shown = json.RawMessage(redactText(inv.seen.known(string(data), inv.secretAnswerKeys(), nil, work), string(data)))
		return h
	}
	theirs := textSet{} // the server's own text that looks like a mark
	for _, m := range markShape.FindAll(data, -1) {
		theirs[string(m)] = true
	}
	last := 0
	hide := func(x any) any {
		if text, isText := x.(string); isText {
			if _, done := h.values[text]; done {
				return x
			}
		}
		last++
		for theirs[markText(last)] {
			last++
		}
		mark := markText(last)
		h.values[mark] = x
		return mark
	}
	secrets := map[string]bool{}
	secret := func(x any) any {
		walkLeaves(plainAnswer(x), func(s string) { secrets[strings.TrimSpace(s)] = true })
		return hide(x)
	}
	if root, ok := v.(*output.Object); ok && c.own {
		if x, there := root.Get(c.field); there {
			root.Set(c.field, output.ReplaceWhen(x, c.secretPaths, c.secretWhen, secret))
		}
	} else {
		keys, when := inv.secretKeys(inv.list.Secrets.Fields)
		output.ReplaceKeysWhen(v, keys, when, secret)
	}
	found := inv.hiddenTexts(secrets, v, work)
	isName := inv.fieldNames()
	v = mapTexts(v, func(x any, text string) any {
		got, hit := found[text]
		if _, isText := x.(string); hit && (isText || got == notShown) {
			return hide(x)
		}
		return x
	}, func(key string) string {
		if _, hit := found[key]; hit && !isName(key) {
			return hide(key).(string)
		}
		return key
	})
	if len(h.values) == 0 {
		return h
	}
	if h.shown, err = output.Marshal(v); err != nil {
		h.shown = json.RawMessage("null")
	}
	return h
}

// hiddenTexts are the texts, numbers and keys of v that hold one of secrets
// or one the run knows, with what is left of each.
func (inv *invocation) hiddenTexts(secrets map[string]bool, v any, work *effort) map[string]string {
	held, done := inv.heldSecrets(work)
	defer done()
	for _, s := range held.common {
		secrets[strings.TrimSpace(s)] = true
	}
	h := newHider(nil, nil, work)
	for s := range secrets {
		// A short one is not looked for: it says nothing, and would hide
		// every 7 of the answer.
		if len(s) >= minSecretRun && !held.isTold[s] {
			h.add(s)
		}
	}
	texts, numbers := textSet{}, map[string]string{}
	add := func(text string) {
		texts[text] = true
		if key, ok := output.NumberKey(text); ok && held.isTold[key] {
			numbers[text] = notShown // in any spelling
		}
	}
	mapTexts(v, func(x any, text string) any { add(text); return x }, func(key string) string { add(key); return key })
	found := h.hideAll(texts.all(), held.hider)
	maps.Copy(found, numbers)
	return found
}

// markText stands for the n-th hidden value, markShape finds one.
func markText(n int) string { return fmt.Sprintf("%s:%d]", strings.TrimSuffix(redacted, "]"), n) }

var markShape = regexp.MustCompile(`\[redacted:[0-9]+\]`)

// back is the data a hook left, each mark in it the value it stands for, in
// a longer text or key too (Bearer [redacted:1]). Such a text is a secret no
// field name tells, so made gets it, to be masked whole.
func (h hiddenAnswer) back(data json.RawMessage, made func(text string)) json.RawMessage {
	if bytes.Equal(data, h.shown) {
		return h.given
	}
	if len(h.values) == 0 {
		return data
	}
	v, err := output.Decode(data)
	if err != nil {
		return data
	}
	real := func(text string) string {
		if v, whole := h.values[text]; whole {
			return textOf(v)
		}
		got := markShape.ReplaceAllStringFunc(text, func(mark string) string {
			if v, ours := h.values[mark]; ours {
				return textOf(v)
			}
			return mark
		})
		if got != text {
			made(got)
		}
		return got
	}
	v = mapTexts(v, func(x any, text string) any {
		if v, whole := h.values[text]; whole {
			return v
		}
		if got := real(text); got != text {
			return got
		}
		return x
	}, real)
	out, err := output.Marshal(v)
	if err != nil {
		return data
	}
	return out
}

// mapTexts replaces every string and number of v by what fn makes of it,
// and every object key by what key does.
func mapTexts(v any, fn func(x any, text string) any, key func(string) string) any {
	switch x := v.(type) {
	case *output.Object:
		for i, k := range x.Keys {
			x.Values[k] = mapTexts(x.Values[k], fn, key)
			if to := key(k); to != k {
				x.RenameAt(i, to)
			}
		}
	case map[string]any:
		for _, k := range sortedKeys(x) {
			item := mapTexts(x[k], fn, key)
			if to := key(k); to != k {
				delete(x, k)
				k = to
			}
			x[k] = item
		}
	case []any:
		for i, item := range x {
			x[i] = mapTexts(item, fn, key)
		}
	case string:
		return fn(x, x)
	case json.Number, float64, int, int64:
		return fn(x, textOf(x))
	}
	return v
}

// redactText is text without a secret, as a hook sees it.
func redactText(k known, text string) string {
	if got := k.hideSecrets(text); got != text {
		return strings.ReplaceAll(got, notShown, redacted)
	}
	return text
}

// hideErrors is a copy of an answer's errors without a secret: in the
// message, the path and the extensions at any depth, as a value and as a
// key.
func (inv *invocation) hideErrors(errs []GraphQLError, work *effort) []GraphQLError {
	if len(errs) == 0 {
		return nil
	}
	said, _ := json.Marshal(errs)
	k := inv.seen.known(string(said), inv.secretAnswerKeys(), nil, work)
	texts := textSet{}
	change := func(errs []GraphQLError, text func(string) string) []GraphQLError {
		value := func(x any, s string) any {
			if got := text(s); got != s {
				return got
			}
			return x
		}
		out := make([]GraphQLError, len(errs))
		for i, e := range errs {
			out[i] = GraphQLError{Message: text(e.Message)}
			if e.Path != nil {
				out[i].Path, _ = mapTexts(jsonValue(e.Path), value, text).([]any)
			}
			if e.Extensions != nil {
				out[i].Extensions, _ = mapTexts(jsonValue(e.Extensions), value, text).(map[string]any)
			}
			if e.Fields != nil {
				out[i].Fields, _ = mapTexts(jsonValue(e.Fields), value, text).(map[string]any)
			}
		}
		return out
	}
	change(errs, func(s string) string { texts[s] = true; return s })
	found := k.secrets.hideAll(texts.all())
	return change(errs, func(s string) string {
		if got, ok := found[s]; ok {
			return strings.ReplaceAll(got, notShown, redacted)
		}
		return s
	})
}
