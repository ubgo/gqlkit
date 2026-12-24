package matrix

import (
	"encoding/json"
	"slices"
	"strings"
)

// The model says what a command line sends, from the rules of the guides
// alone. It works on trees: a map is an object, nil is null, and a key that is
// not there was left out.
type tree = map[string]any

// gift is a value a person gives at a path, by a flag, a word or JSON.
type gift struct {
	path  string
	value any
	// object says that it is a whole object as JSON.
	object bool
}

// source is a value the app gives at a path.
type source struct {
	path string
	how  setting // one of sources
	// value is what it gives; missing says that it has none this time.
	value   any
	missing bool
	// either says that a refusal is as good as the value.
	either bool
	// wrong is a value a person could not type: no choice of a hook.
	wrong bool
	// open says that the person may give another.
	open bool
}

// request is what a run must do.
type request struct {
	refused bool
	// mayRefuse allows exit 2 beside what is sent.
	mayRefuse bool
	sent      tree
	// quiet are the paths whose functions must not be called: the person gave
	// the value. A line refused for what is typed calls none at all.
	quiet []string
	early bool
}

var (
	refusal = request{refused: true}
	early   = request{refused: true, early: true}
)

// at walks to a path: whether its parent is there, and is an object.
func at(t tree, path string) (parent tree, key string, null bool) {
	steps := strings.Split(path, ".")
	for _, s := range steps[:len(steps)-1] {
		next, there := t[s]
		if !there {
			return nil, "", false
		}
		if t, there = next.(tree); !there {
			return nil, "", true
		}
	}
	return t, steps[len(steps)-1], false
}

// put writes a value and the objects above it. It fails where something is
// there already, or null stands above.
func put(t tree, path string, v any) bool {
	steps := strings.Split(path, ".")
	for _, s := range steps[:len(steps)-1] {
		if _, there := t[s]; !there {
			t[s] = tree{}
		}
		next, ok := t[s].(tree)
		if !ok {
			return false
		}
		t = next
	}
	last := steps[len(steps)-1]
	if _, there := t[last]; there {
		return false
	}
	t[last] = v
	return true
}

// model is the request of a command: what the person gives, what the app
// gives, and the paths the schema requires, outer ones first.
func model(gifts []gift, app []source, required []string) (r request) {
	r = request{sent: tree{}}
	for _, g := range gifts { // one way for each field
		if !put(r.sent, g.path, copied(g.value)) {
			return early
		}
		// null for a whole object is sent or refused, and never dropped.
		r.mayRefuse = r.mayRefuse || g.object && g.value == nil
	}
	var late []source
	for _, s := range app {
		parent, key, null := at(r.sent, s.path)
		_, given := parent[key]
		switch {
		case given && !s.open:
			return early
		case given:
			r.quiet = append(r.quiet, s.path)
		case null && !s.open && s.how != byDefault:
			return refusal
		case null: // never replaced by an object of the app's making
			r.mayRefuse = true
		case s.how == whenGiven:
			late = append(late, s)
		default:
			r.give(s)
		}
	}
	// A required object with a filled field is sent even when nobody gives it.
	// With no value for it, an empty object and a refusal are both right.
	for _, path := range required {
		holds := func(s source) bool { return s.how&(fill|whenGiven) != 0 && strings.HasPrefix(s.path, path+".") }
		if parent, key, _ := at(r.sent, path); parent != nil && slices.ContainsFunc(app, holds) {
			if _, there := parent[key]; !there {
				parent[key] = tree{}
				defer func() { r.mayRefuse = r.mayRefuse || len(parent[key].(tree)) == 0 }()
			}
		}
	}
	// The object of these is sent only when something else puts it there.
	for _, s := range late {
		if parent, _, _ := at(r.sent, s.path); parent != nil {
			r.give(s)
		}
	}
	for _, path := range required {
		parent, key, _ := at(r.sent, path)
		if parent == nil && slices.ContainsFunc(app, func(s source) bool { return s.path == path && s.how == fill && s.missing }) {
			r.mayRefuse = true // its function should have had a value
		}
		if v, there := parent[key]; parent != nil && (!there || v == nil) {
			return refusal
		}
	}
	return r
}

func (r *request) give(s source) {
	r.mayRefuse = r.mayRefuse || s.either
	r.refused = r.refused || s.wrong && !s.missing
	if !s.missing {
		put(r.sent, s.path, copied(s.value))
	}
}

// copied is a value nothing else holds.
func copied(v any) any {
	if t, ok := v.(tree); ok {
		out := tree{}
		for k, one := range t {
			out[k] = copied(one)
		}
		return out
	}
	return v
}

// words are what a question may show for a path: null and an empty text as
// themselves, the schema's default only for a field left out of an object that
// is sent.
func words(sent tree, path, schemaDefault string) []string {
	const none = "(none)"
	parent, key, null := at(sent, path)
	if null {
		return []string{none, "null"}
	}
	if parent == nil {
		return []string{none}
	}
	v, there := parent[key]
	switch {
	case !there && schemaDefault != "":
		return []string{shown(value(schemaDefault))}
	case !there:
		return []string{none}
	}
	return []string{shown(v)}
}

func shown(v any) string {
	switch v := v.(type) {
	case string:
		if v == "" {
			return `""`
		}
		return v
	case json.Number:
		return v.String()
	}
	return text(v)
}

// value reads JSON with every digit kept.
func value(text string) any {
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return "not JSON: " + text
	}
	return v
}

// text is a value as JSON, its keys in order.
func text(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return err.Error()
	}
	return strings.TrimSpace(b.String())
}
