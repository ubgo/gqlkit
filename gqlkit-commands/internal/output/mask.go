package output

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaskWhen replaces the values at the given paths with mask, in place.
// Paths are the generator's secret paths: ".field", ".list[].field",
// ".[].field"; "." is the whole answer, which is why the masked value is
// returned. A missing or null value is left alone, so null stays null.
// when maps a path to the Boolean field beside it (the generator's
// SecretWhen): a value whose object has that field false is left as it is;
// a missing or non-false field masks.
func MaskWhen(v any, paths []string, when map[string]string, mask string) any {
	return ReplaceWhen(v, paths, when, func(any) any { return mask })
}

// ReplaceWhen replaces what MaskWhen masks by what fn makes of it.
func ReplaceWhen(v any, paths []string, when map[string]string, fn func(any) any) any {
	for _, p := range paths {
		segs := splitPath(p)
		if len(segs) == 0 && v != nil {
			return fn(v)
		}
		replacePath(v, segs, when[p], fn)
	}
	return v
}

// plainRow reports whether an object's condition field says its value is
// not secret: present and false.
func plainRow(o *Object, when string) bool {
	if when == "" {
		return false
	}
	b, ok := o.Values[when].(bool)
	return ok && !b
}

// splitPath turns ".a[].b" into ["a", "[]", "b"] and ".[].x" into ["[]", "x"].
func splitPath(p string) []string {
	var out []string
	for _, part := range strings.Split(strings.TrimPrefix(p, "."), ".") {
		if part == "" {
			continue
		}
		for strings.HasPrefix(part, "[]") {
			out = append(out, "[]")
			part = strings.TrimPrefix(part, "[]")
		}
		name, iter := strings.CutSuffix(part, "[]")
		if name != "" {
			out = append(out, name)
		}
		if iter {
			out = append(out, "[]")
		}
	}
	return out
}

func replacePath(v any, segs []string, when string, fn func(any) any) {
	if len(segs) == 0 {
		return
	}
	seg, rest := segs[0], segs[1:]
	switch t := v.(type) {
	case []any:
		if seg != "[]" {
			for _, x := range t {
				replacePath(x, segs, when, fn)
			}
			return
		}
		for i, x := range t {
			if len(rest) == 0 {
				if x != nil {
					t[i] = fn(x)
				}
				continue
			}
			replacePath(x, rest, when, fn)
		}
	case *Object:
		if seg == "[]" {
			replacePath(v, rest, when, fn)
			return
		}
		x, ok := t.Values[seg]
		if !ok {
			return
		}
		if _, list := x.([]any); len(rest) == 0 || !list && listLevels(rest) {
			// A secret list's field that holds no list is masked whole.
			if x != nil && !plainRow(t, when) {
				t.Values[seg] = fn(x)
			}
			return
		}
		replacePath(x, rest, when, fn)
	}
}

// listLevels reports whether a path's rest is the items of a list alone.
func listLevels(segs []string) bool {
	for _, s := range segs {
		if s != "[]" {
			return false
		}
	}
	return true
}

// Fold is a field name as encoding/json compares names when it fills a
// struct: without case (and a few letters Unicode folds to ASCII ones, the
// Kelvin sign to k). Two names with one Fold are one field to a Go program.
func Fold(name string) string {
	plain := true
	for i := range len(name) {
		if c := name[i]; c >= utf8.RuneSelf || c >= 'A' && c <= 'Z' {
			plain = false
			break
		}
	}
	if plain {
		return name
	}
	return strings.Map(func(r rune) rune {
		if r >= utf8.RuneSelf {
			// The smallest rune of the letter's folding orbit.
			for {
				next := unicode.SimpleFold(r)
				if next <= r {
					r = next
					break
				}
				r = next
			}
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}, name)
}

// NamedSecrets are the secrets of a value whose shape no list describes
// (--select, api graphql, a Go value a handler prints), by the object key
// each is under. Every name is folded (Fold) and matches in any case: a Go
// struct's field Codes holds the answer's codes.
type NamedSecrets struct {
	Keys map[string]bool
	// When maps a key to the Boolean field beside it: a value whose object
	// has that field false is left as it is, unless a second key of that
	// name says otherwise.
	When map[string]string
	// Lists are the keys that hold a list of secrets, with how many lists
	// are in one another: such a list keeps its length and its nulls, as at a
	// secret path (.codes[]).
	Lists map[string]int
}

// MaskKeysWhen masks the value of every key the secrets name, at any depth.
func MaskKeysWhen(v any, secrets NamedSecrets, mask string) {
	secrets.replace(v, true, func(any) any { return mask })
}

// ReplaceKeysWhen replaces what MaskKeysWhen masks by what fn makes of it.
func ReplaceKeysWhen(v any, secrets NamedSecrets, fn func(any) any) { secrets.replace(v, true, fn) }

// MaskAdded is MaskKeysWhen for the marked keys (Object.MarkAdded) and all
// that is in them, leaving the rest to the secret paths.
func MaskAdded(v any, secrets NamedSecrets, mask string) {
	secrets.replace(v, false, func(any) any { return mask })
}

// each replaces a secret, or each item of a list of them down to depth.
func each(x any, depth int, fn func(any) any) any {
	l, ok := x.([]any)
	if !ok || depth == 0 {
		return fn(x)
	}
	for i, it := range l {
		if it != nil {
			l[i] = each(it, depth-1, fn)
		}
	}
	return l
}

// replace replaces by name: every key (all), or the marked ones.
func (s NamedSecrets) replace(v any, all bool, fn func(any) any) {
	folded := map[string]string{} // an answer repeats a few names many times
	fold := func(k string) string {
		f, ok := folded[k]
		if !ok {
			f = Fold(k)
			folded[k] = f
		}
		return f
	}
	open := func(o *Object, when string) bool {
		found := false
		for _, k := range o.Keys {
			if when == "" || fold(k) != when {
				continue
			}
			if !plainRow(o, k) {
				return false
			}
			found = true
		}
		return found
	}
	var walk func(v any, all bool)
	walk = func(v any, all bool) {
		switch t := v.(type) {
		case []any:
			for _, x := range t {
				walk(x, all)
			}
		case *Object:
			for _, k := range t.Keys {
				x, name, named := t.Values[k], fold(k), all || t.added[k]
				if !named || !s.Keys[name] {
					walk(x, named)
				} else if x != nil && !open(t, s.When[name]) {
					t.Values[k] = each(x, s.Lists[name], fn)
				}
			}
		}
	}
	walk(v, all)
}
