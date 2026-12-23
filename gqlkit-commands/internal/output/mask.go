package output

import "strings"

// MaskWhen replaces the values at the given paths with mask, in place.
// Paths are the generator's secret paths: ".field", ".list[].field",
// ".[].field"; "." is the whole answer, which is why the masked value is
// returned. A missing or null value is left alone, so null stays null.
// when maps a path to the Boolean field beside it (the generator's
// SecretWhen): a value whose object has that field false is left as it is;
// a missing or non-false field masks.
func MaskWhen(v any, paths []string, when map[string]string, mask string) any {
	for _, p := range paths {
		segs := splitPath(p)
		if len(segs) == 0 && v != nil {
			return mask
		}
		maskPath(v, segs, when[p], mask)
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

// MaskKeysWhen replaces the value of every object key named in keys, at
// any depth, for a selection the generator did not see (--select, api
// graphql). when maps a key to the Boolean field beside it: a value whose
// object has that field false is left as it is.
func MaskKeysWhen(v any, keys map[string]bool, when map[string]string, mask string) {
	ReplaceKeysWhen(v, keys, when, func(any) any { return mask })
}

// ReplaceKeysWhen replaces what MaskKeysWhen masks by what fn makes of it.
func ReplaceKeysWhen(v any, keys map[string]bool, when map[string]string, fn func(any) any) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			ReplaceKeysWhen(x, keys, when, fn)
		}
	case *Object:
		for _, k := range t.Keys {
			x := t.Values[k]
			if keys[k] {
				if x != nil && !plainRow(t, when[k]) {
					t.Values[k] = fn(x)
				}
				continue
			}
			ReplaceKeysWhen(x, keys, when, fn)
		}
	}
}
