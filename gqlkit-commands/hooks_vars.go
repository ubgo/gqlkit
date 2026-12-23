package commands

import (
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What a hook without NeedsSecrets and a dry run see of the variables: no
// secret. A before hook may change them, so each hidden value has a mark of
// its own for it, and stands again wherever the hook left the mark, moved it
// or copied it. A mark never reaches the API as a value. What the hook leaves
// is what is sent: one it removed is gone, but one it wrote over is refused.

// hiddenVars is what shownVars hid, which back puts in again.
type hiddenVars struct {
	// given are the variables as plain JSON values (jsonValue) and names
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
	places []hiddenPlace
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
	shown := inv.hideVars(h, vars, work)
	h.placed(shown, hiddenPlace{})
	return shown, h
}

func (inv *invocation) hideVars(hidden *hiddenVars, vars map[string]any, work *effort) map[string]any {
	h, done := inv.heldSecrets(work)
	defer done()
	hidden.given, hidden.values, hidden.made = map[string]any{}, map[string]any{}, map[string]any{}
	shown := make(map[string]any, len(vars))
	for k, v := range vars {
		hidden.given[k] = jsonValue(v)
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

// hiddenPlace is where the hook got a mark: its path, and the object it is
// a field of (nil in a list), which the hook may have moved.
type hiddenPlace struct {
	mark  string
	path  []any
	of    map[string]any
	lists []int // the length of each list on the path
}

// placed records the place of each mark in v.
func (h *hiddenVars) placed(v any, at hiddenPlace) {
	under := func(step any) hiddenPlace {
		return hiddenPlace{path: append(slices.Clip(at.path), step), lists: at.lists}
	}
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			next := under(k)
			next.of = x
			h.placed(item, next)
		}
	case []any:
		for i, item := range x {
			next := under(i)
			next.lists = append(slices.Clip(at.lists), len(x))
			h.placed(item, next)
		}
	case string:
		if h.isMark(x) {
			at.mark = x
			h.places = append(h.places, at)
		}
	}
}

// back is what the hook left, with the real value wherever it left, moved or
// copied the mark of one, in a longer text and as a key too. A Go value of
// the app's it did not change is that value again.
func (h *hiddenVars) back(left map[string]any) (next map[string]any, err error) {
	next = make(map[string]any, len(left))
	was, marks := map[string]any{}, map[string]bool{}
	for k, v := range left {
		was[k] = jsonValue(v)
		eachText(was[k], func(text string) {
			for _, m := range anyMark.FindAllString(text, -1) {
				marks[m] = true
			}
		})
	}
	if h.wrote(was, marks) {
		return nil, failure(commandspec.CodeHook, commandspec.ExitAPIError, "a before hook wrote over a secret it was not shown (%s); nothing was sent (a hook that sets secrets needs commands.NeedsSecrets)", specText(redacted))
	}
	ok := true
	for k, v := range left {
		now := mapTexts(output.Clone(was[k]), func(x any, text string) any {
			if real, hidden := h.values[text]; hidden {
				return output.Clone(real)
			}
			if got := h.realText(text, &ok); got != text {
				return got
			}
			return x
		}, func(key string) string { return h.realText(key, &ok) })
		switch made, isMade := h.made[k]; {
		case isMade && reflect.DeepEqual(now, h.given[k]):
			next[k] = made
		case reflect.DeepEqual(now, was[k]):
			next[k] = output.Clone(v)
		default:
			next[k] = now
		}
	}
	if !ok {
		return nil, failure(commandspec.CodeHook, commandspec.ExitAPIError, "a before hook left %s where it stands for no secret of the request; nothing was sent (a hook that reads secrets needs commands.NeedsSecrets)", specText(redacted))
	}
	return next, nil
}

// wrote reports whether the hook put something else over a mark: in the
// object it got the mark in, wherever that is now, or at the mark's place in
// an object it made anew; in a list, whose items may have moved, only where
// marks (those it left) has the mark no more. Removing one is no such write.
func (h *hiddenVars) wrote(left map[string]any, marks map[string]bool) bool {
	for _, p := range h.places {
		if p.of != nil && len(p.path) > 1 {
			if v, there := p.of[p.path[len(p.path)-1].(string)]; there && !holdsMark(v) {
				return true
			}
		}
		if v, there := p.in(left); there && !holdsMark(v) && (len(p.lists) == 0 || !marks[p.mark]) {
			return true
		}
	}
	return false
}

// holdsMark reports whether v is a text with a mark.
func holdsMark(v any) bool {
	text, ok := v.(string)
	return ok && anyMark.MatchString(text)
}

// in is the value at p's place in what a hook left, unless a list on the way
// has another length: its items are others then.
func (p hiddenPlace) in(left map[string]any) (v any, there bool) {
	v = left
	lists := p.lists
	for _, step := range p.path {
		switch k := step.(type) {
		case string:
			obj, _ := v.(map[string]any)
			if v, there = obj[k]; !there {
				return nil, false
			}
		case int:
			items, _ := v.([]any)
			if len(items) != lists[0] {
				return nil, false
			}
			v, lists = items[k], lists[1:]
		}
	}
	return v, true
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
