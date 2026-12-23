package commands

import (
	"reflect"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// What a before hook leaves in Variables is what is sent: a variable or a
// field it removed is gone, one it added goes along, a map it put in place
// of the old one is the new one. A hook without NeedsSecrets saw [redacted]
// for each secret; where it left that place, the real value goes back.

// hiddenVars pairs the variables a hook got with the real ones.
type hiddenVars struct {
	given, shown map[string]any
	// objects finds the real object behind one of the hook's by its
	// address, wherever in a list the hook moved it to.
	objects map[uintptr]hiddenObject
	// said: a real value holds the text [redacted] itself; lost: the hook
	// left one where no secret of the run belongs; wrote: it put something
	// else over one.
	said, lost, wrote bool
}

// hiddenObject is an object as the hook got it (kept, so its address stays
// its own), as it was shown, and the real one.
type hiddenObject struct{ hooks, shown, given map[string]any }

// hideVars pairs given with shown, the copy the hook gets.
func hideVars(given, shown map[string]any) *hiddenVars {
	h := &hiddenVars{given: given, shown: output.Clone(shown).(map[string]any), objects: map[uintptr]hiddenObject{}}
	h.pair(shown, h.shown, given)
	return h
}

// pair finds the objects of the hook's copy at any depth.
func (h *hiddenVars) pair(hooks, shown, given any) {
	switch x := hooks.(type) {
	case map[string]any:
		s, g := objectOf(shown), objectOf(given)
		h.objects[reflect.ValueOf(x).Pointer()] = hiddenObject{x, s, g}
		for k, v := range x {
			h.pair(v, s[k], g[k])
		}
	case []any:
		s, g := listOf(shown), listOf(given)
		for i, v := range x {
			h.pair(v, itemOf(s, i), itemOf(g, i))
		}
	case string:
		was, _ := given.(string)
		h.said = h.said || strings.Contains(was, redacted)
	}
}

// back is a copy of what the hook left with every secret real again.
func (h *hiddenVars) back(left map[string]any) map[string]any {
	return h.object(left, h.shown, h.given)
}

func (h *hiddenVars) value(left, shown, given any) any {
	if isHidden(shown, given) {
		h.wrote = h.wrote || left != redacted
		return output.Clone(given)
	}
	switch x := left.(type) {
	case map[string]any:
		if o, ok := h.objects[reflect.ValueOf(x).Pointer()]; ok {
			return h.object(x, o.shown, o.given)
		}
		return h.object(x, objectOf(shown), objectOf(given))
	case []any:
		return h.list(x, listOf(shown), listOf(given))
	case string:
		h.lost = h.lost || !h.said && strings.Contains(x, redacted)
	}
	return output.Clone(left)
}

func (h *hiddenVars) object(left, shown, given map[string]any) map[string]any {
	out := make(map[string]any, len(left))
	for k, v := range left {
		out[k] = h.value(v, shown[k], given[k])
	}
	return out
}

// list is value for a list. The hook may have moved, dropped or added
// items: an object is found by its address, and the n-th [redacted] is the
// n-th secret as long as there are as many of them. Any other item is the
// one at its place where the list kept its length or grew.
func (h *hiddenVars) list(left, shown, given []any) []any {
	var secrets []any
	for i, s := range shown {
		if isHidden(s, itemOf(given, i)) {
			secrets = append(secrets, given[i])
		}
	}
	marks := 0
	for _, v := range left {
		if v == redacted {
			marks++
		}
	}
	inOrder := len(secrets) > 0 && marks == len(secrets)
	out := make([]any, len(left))
	for i, v := range left {
		switch {
		case inOrder && v == redacted:
			out[i], secrets = output.Clone(secrets[0]), secrets[1:]
		case inOrder || len(left) < len(shown):
			out[i] = h.value(v, nil, nil)
		default:
			out[i] = h.value(v, itemOf(shown, i), itemOf(given, i))
		}
	}
	return out
}

// isHidden reports whether a hook saw [redacted] in place of given.
func isHidden(shown, given any) bool { return shown == redacted && given != redacted }

func objectOf(v any) map[string]any { m, _ := v.(map[string]any); return m }

func listOf(v any) []any { l, _ := v.([]any); return l }

func itemOf(l []any, i int) any {
	if i < len(l) {
		return l[i]
	}
	return nil
}
