package commands

import (
	"reflect"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// What a hook without NeedsSecrets and a dry run see of the variables: no
// secret. A before hook may change them, so each hidden value has a mark of
// its own for it, and stands again wherever the hook left the mark, moved it
// or copied it. A mark never reaches the API as a value.

// hiddenVars is what shownVars hid, which back puts in again.
type hiddenVars struct {
	// given are the variables as plain JSON values (plainValue) and names
	// the secret ones.
	given map[string]any
	names map[string]bool
	// values are the hidden values and keys by the mark that stands for
	// each, theirs the marks the variables or the document held before, and
	// last the number of the last one. one: each is [redacted], for a dry
	// run, which nothing is put back in.
	values map[string]any
	theirs map[string]bool
	last   int
	one    bool
	// made are the Go values of the app's that hold a secret: the hook got
	// plain JSON in place of each.
	made map[string]any
}

// shown is shownVars for the dry run, the confirmation question and an
// after hook, whose changes to the variables count for nothing.
func (inv *invocation) shown(vars map[string]any, names map[string]bool, work *effort) map[string]any {
	return inv.hideVars(&hiddenVars{names: names, one: true}, vars, work)
}

// shownVars is vars as a before hook without NeedsSecrets sees them: the
// secret variables by name and every value the run knows is secret, inside
// a longer text and as an object's key too, are [redacted], a second one
// [redacted:2]. doc is the document it sees.
func (inv *invocation) shownVars(vars map[string]any, names map[string]bool, doc string, work *effort) (map[string]any, *hiddenVars) {
	h := &hiddenVars{names: names, theirs: map[string]bool{}}
	h.addTheirs(doc)
	return inv.hideVars(h, vars, work), h
}

func (inv *invocation) hideVars(hidden *hiddenVars, vars map[string]any, work *effort) map[string]any {
	h, done := inv.heldSecrets(work)
	defer done()
	hidden.given, hidden.values, hidden.made = map[string]any{}, map[string]any{}, map[string]any{}
	shown := make(map[string]any, len(vars))
	for k, v := range vars {
		hidden.given[k] = plainValue(v)
		shown[k] = output.Clone(hidden.given[k])
	}
	if !hidden.one {
		eachText(shown, hidden.addTheirs)
	}
	for _, name := range sortedKeys(hidden.names) {
		hideAt(shown, strings.Split(name, "."), hidden.hide)
	}
	texts := textSet{}
	eachText(shown, func(text string) { texts[text] = true })
	found := h.holding(texts.all(), work)
	isName := inv.fieldNames()
	for _, k := range sortedKeys(shown) {
		before := hidden.last
		shown[k] = hidden.hideFound(shown[k], found, isName)
		if isPlain(vars[k]) {
			continue
		}
		if hidden.last == before && !hidesUnder(hidden.names, k) {
			shown[k] = vars[k] // nothing in it is secret
			continue
		}
		hidden.made[k] = vars[k]
	}
	return shown
}

func (h *hiddenVars) addTheirs(text string) {
	for _, m := range anyMark.FindAllString(text, -1) {
		h.theirs[m] = true
	}
}

// anyMark finds the mark of any hidden value.
var anyMark = regexp.MustCompile(`\[redacted(:[0-9]+)?\]`)

// hide gives the mark that stands for v.
func (h *hiddenVars) hide(v any) any {
	h.last++
	if h.one {
		return redacted
	}
	mark := markText(h.last)
	if h.last == 1 && !h.theirs[redacted] {
		mark = redacted
	}
	for h.theirs[mark] {
		h.last++
		mark = markText(h.last)
	}
	h.values[mark] = v
	return mark
}

// hideKey is hide for an object's key, which no other key may be.
func (h *hiddenVars) hideKey(k string) string {
	h.last++
	for h.theirs[markText(h.last)] {
		h.last++
	}
	h.values[markText(h.last)] = k
	return markText(h.last)
}

// hideFound hides what found holds in v.
func (h *hiddenVars) hideFound(v any, found map[string]bool, isName func(string) bool) any {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(x) {
			item := h.hideFound(x[k], found, isName)
			if found[k] && !isName(k) {
				delete(x, k)
				k = h.hideKey(k)
			}
			x[k] = item
		}
	case []any:
		for i, item := range x {
			x[i] = h.hideFound(item, found, isName)
		}
	default:
		if text := searched(v); text != "" && found[text] && !h.isMark(v) {
			return h.hide(v)
		}
	}
	return v
}

// isMark reports whether v is a mark hide gave.
func (h *hiddenVars) isMark(v any) bool {
	text, ok := v.(string)
	if !ok {
		return false
	}
	_, ok = h.values[text]
	return ok || h.one && text == redacted
}

// back puts the real values in next, the variables a hook left, wherever it
// left, moved or copied the mark of one, in a longer text and as a key too.
// A secret argument stays as it was given, whatever the hook wrote over it.
// A Go value it did not change is the app's own again. ok is false for a
// mark that stands for nothing here (one of another request, an object's in
// a longer text): the API would take it for the value.
func (h *hiddenVars) back(next map[string]any) (ok bool) {
	was, now := map[string]any{}, map[string]any{}
	for k, v := range next {
		was[k] = plainValue(v)
		now[k] = output.Clone(was[k])
	}
	for name := range h.names {
		h.keep(h.given, now, strings.Split(name, "."))
	}
	ok = true
	for k := range next {
		v, there := now[k]
		if !there {
			delete(next, k)
			continue
		}
		v = mapTexts(v, func(x any, text string) any {
			if real, hidden := h.values[text]; hidden {
				return output.Clone(real)
			}
			if got := h.realText(text, &ok); got != text {
				return got
			}
			return x
		}, func(key string) string { return h.realText(key, &ok) })
		switch made, isMade := h.made[k]; {
		case isMade && reflect.DeepEqual(v, h.given[k]):
			next[k] = made
		case !reflect.DeepEqual(v, was[k]):
			next[k] = v
		}
	}
	return ok
}

// realText is text with each mark in it replaced by its text or number; ok
// becomes false for a mark that has none.
func (h *hiddenVars) realText(text string, ok *bool) string {
	return anyMark.ReplaceAllStringFunc(text, func(mark string) string {
		switch real := h.values[mark].(type) {
		case nil, bool, map[string]any, []any:
			*ok = *ok && h.theirs[mark]
			return mark
		default:
			return textOf(real)
		}
	})
}

// keep gives back, in next, the real value of each secret at path the hook
// wrote something else over than a mark: it may not change what it does
// not see. A secret it made up where none was given is dropped.
func (h *hiddenVars) keep(given, next any, path []string) {
	if items, ok := next.([]any); ok {
		was, _ := given.([]any)
		for i, item := range items {
			var g any
			if i < len(was) {
				g = was[i]
			}
			h.keep(g, item, path)
		}
		return
	}
	n, ok := next.(map[string]any)
	if !ok {
		return
	}
	g, _ := given.(map[string]any)
	k := path[0]
	if len(path) > 1 {
		h.keep(g[k], n[k], path[1:])
		return
	}
	left, there := n[k]
	if text, isText := left.(string); !there || isText && anyMark.MatchString(text) {
		return
	}
	if v, wasGiven := g[k]; wasGiven {
		n[k] = output.Clone(v)
		return
	}
	delete(n, k)
}

// copyVars is a copy a hook may change.
func copyVars(vars map[string]any) map[string]any {
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		out[k] = output.Clone(v)
	}
	return out
}

// hidesUnder reports whether a name of names is the variable or in it.
func hidesUnder(names map[string]bool, variable string) bool {
	for name := range names {
		if top, _, _ := strings.Cut(name, "."); top == variable {
			return true
		}
	}
	return false
}

// hideAt replaces the value at path in v by what hide makes of it, going
// into every item of a list on the way.
func hideAt(v any, path []string, hide func(any) any) {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			hideAt(item, path, hide)
		}
	case map[string]any:
		if _, ok := x[path[0]]; !ok {
			return
		}
		if len(path) == 1 {
			x[path[0]] = hide(x[path[0]])
			return
		}
		hideAt(x[path[0]], path[1:], hide)
	}
}
