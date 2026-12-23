package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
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
// any other, with their conditions), whether or not this command shows them, and every text that holds one of those values or a
// secret the run read. Data that is not JSON is left to the runner's own
// error, and shown only when it holds none.
func (inv *invocation) hideAnswer(c *call, data json.RawMessage) hiddenAnswer {
	h := hiddenAnswer{shown: data, given: data, values: map[string]any{}}
	v, err := output.Decode(data)
	if err != nil {
		h.shown = json.RawMessage(redactText(inv.seen.known(string(data), inv.secretAnswerKeys(), nil), string(data)))
		return h
	}
	start := 1
	for bytes.Contains(data, []byte(markText(start))) {
		start++ // the server's own text looks like a mark
	}
	hide := func(x any) any {
		if _, done := h.values[textOf(x)]; done {
			return x
		}
		mark := markText(start + len(h.values))
		h.values[mark] = x
		return mark
	}
	secrets := map[string]bool{}
	for _, s := range inv.seen.allSecrets() {
		secretTexts(s, func(x string) { secrets[strings.TrimSpace(x)] = true })
	}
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
	// A short one is not looked for: it says nothing, and would hide every
	// 7 of the answer.
	maps.DeleteFunc(secrets, func(s string, _ bool) bool { return len(s) < minSecretRun })
	hider := newHider(secrets, nil)
	v = mapTexts(v, func(x any, text string) any {
		got := hider.hide(text)
		if _, isText := x.(string); got == notShown || isText && got != text {
			return hide(x)
		}
		return x
	})
	if len(h.values) == 0 {
		return h
	}
	if h.shown, err = json.Marshal(v); err != nil {
		h.shown = json.RawMessage("null")
	}
	return h
}

// markText stands for the n-th hidden value.
func markText(n int) string { return fmt.Sprintf("%s:%d]", strings.TrimSuffix(redacted, "]"), n) }

// back is the data a hook left, each mark in it the value it stands for.
func (h hiddenAnswer) back(data json.RawMessage) json.RawMessage {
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
	v = mapTexts(v, func(x any, text string) any {
		if real, ok := h.values[text]; ok {
			return real
		}
		return x
	})
	out, err := json.Marshal(v)
	if err != nil {
		return data
	}
	return out
}

// mapTexts replaces every string and number of v by what fn makes of it.
func mapTexts(v any, fn func(x any, text string) any) any {
	switch x := v.(type) {
	case *output.Object:
		for _, k := range x.Keys {
			x.Values[k] = mapTexts(x.Values[k], fn)
		}
	case map[string]any:
		for k, item := range x {
			x[k] = mapTexts(item, fn)
		}
	case []any:
		for i, item := range x {
			x[i] = mapTexts(item, fn)
		}
	case string:
		return fn(x, x)
	case json.Number, float64:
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
// message, the path and the extensions at any depth.
func (inv *invocation) hideErrors(errs []GraphQLError) []GraphQLError {
	if len(errs) == 0 {
		return nil
	}
	said, _ := json.Marshal(errs)
	k := inv.seen.known(string(said), inv.secretAnswerKeys(), nil)
	clean := func(x any, text string) any {
		if got := redactText(k, text); got != text {
			return got
		}
		return x
	}
	out := make([]GraphQLError, len(errs))
	for i, e := range errs {
		out[i] = GraphQLError{Message: redactText(k, e.Message)}
		if e.Path != nil {
			out[i].Path, _ = mapTexts(output.Clone(e.Path), clean).([]any)
		}
		if e.Extensions != nil {
			out[i].Extensions = make(map[string]any, len(e.Extensions))
			for name, x := range e.Extensions {
				out[i].Extensions[redactText(k, name)] = mapTexts(output.Clone(x), clean)
			}
		}
	}
	return out
}
