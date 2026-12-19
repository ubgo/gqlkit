package output

import "strings"

// Mask replaces the values at the given paths with mask, in place. Paths
// are the generator's secret paths: ".field", ".list[].field", ".[].field".
// A missing or null value is left alone, so null stays null.
func Mask(v any, paths []string, mask string) {
	for _, p := range paths {
		maskPath(v, splitPath(p), mask)
	}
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

func maskPath(v any, segs []string, mask string) {
	if len(segs) == 0 {
		return
	}
	seg, rest := segs[0], segs[1:]
	switch t := v.(type) {
	case []any:
		if seg != "[]" {
			for _, x := range t {
				maskPath(x, segs, mask)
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
			maskPath(x, rest, mask)
		}
	case *Object:
		if seg == "[]" {
			maskPath(v, rest, mask)
			return
		}
		x, ok := t.Values[seg]
		if !ok {
			return
		}
		if len(rest) == 0 {
			if x != nil {
				t.Values[seg] = mask
			}
			return
		}
		maskPath(x, rest, mask)
	}
}

// MaskKeys replaces the value of every object key named in keys, at any
// depth. It is the fallback when --select replaced the selection the
// generator computed secret paths for.
func MaskKeys(v any, keys map[string]bool, mask string) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			MaskKeys(x, keys, mask)
		}
	case *Object:
		for _, k := range t.Keys {
			x := t.Values[k]
			if keys[k] {
				if _, composite := x.(*Object); !composite && x != nil {
					t.Values[k] = mask
					continue
				}
			}
			MaskKeys(x, keys, mask)
		}
	}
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
