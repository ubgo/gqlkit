package output

import "strings"

// Mask replaces the values at the given paths with mask, in place. Paths
// are the generator's secret paths: ".field", ".list[].field", ".[].field".
// A missing or null value is left alone, so null stays null.
func Mask(v any, paths []string, mask string) { MaskWhen(v, paths, nil, mask) }

// MaskWhen is Mask with conditions: when maps a path to the Boolean field
// beside it (the generator's SecretWhen); a value whose object has that
// field false is left as it is. A missing or non-false field masks.
func MaskWhen(v any, paths []string, when map[string]string, mask string) {
	for _, p := range paths {
		maskPath(v, splitPath(p), when[p], mask)
	}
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

func maskPath(v any, segs []string, when, mask string) {
	if len(segs) == 0 {
		return
	}
	seg, rest := segs[0], segs[1:]
	switch t := v.(type) {
	case []any:
		if seg != "[]" {
			for _, x := range t {
				maskPath(x, segs, when, mask)
			}
			return
		}
		for i, x := range t {
			if len(rest) == 0 {
				if x != nil {
					t[i] = mask
				}
				continue
			}
			maskPath(x, rest, when, mask)
		}
	case *Object:
		if seg == "[]" {
			maskPath(v, rest, when, mask)
			return
		}
		x, ok := t.Values[seg]
		if !ok {
			return
		}
		if len(rest) == 0 {
			if x != nil && !plainRow(t, when) {
				t.Values[seg] = mask
			}
			return
		}
		maskPath(x, rest, when, mask)
	}
}

// MaskKeys replaces the value of every object key named in keys, at any
// depth. It is the fallback when --select replaced the selection the
// generator computed secret paths for.
func MaskKeys(v any, keys map[string]bool, mask string) { MaskKeysWhen(v, keys, nil, mask) }

// MaskKeysWhen is MaskKeys with conditions: when maps a key to the Boolean
// field beside it (LeafWhen); a value whose object has that field false
// is left as it is.
func MaskKeysWhen(v any, keys map[string]bool, when map[string]string, mask string) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			MaskKeysWhen(x, keys, when, mask)
		}
	case *Object:
		for _, k := range t.Keys {
			x := t.Values[k]
			if keys[k] {
				if _, composite := x.(*Object); !composite && x != nil {
					if !plainRow(t, when[k]) {
						t.Values[k] = mask
					}
					continue
				}
			}
			MaskKeysWhen(x, keys, when, mask)
		}
	}
}

// LeafWhen is the condition of each path's last field name (for
// MaskKeysWhen), from the paths' conditions.
func LeafWhen(when map[string]string) map[string]string {
	out := map[string]string{}
	for p, w := range when {
		segs := splitPath(p)
		for i := len(segs) - 1; i >= 0; i-- {
			if segs[i] != "[]" {
				out[segs[i]] = w
				break
			}
		}
	}
	return out
}

// LeafNames is the last field name of each path.
func LeafNames(paths []string) map[string]bool {
	out := map[string]bool{}
	for _, p := range paths {
		segs := splitPath(p)
		for i := len(segs) - 1; i >= 0; i-- {
			if segs[i] != "[]" {
				out[segs[i]] = true
				break
			}
		}
	}
	return out
}
