package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Half of a surrogate pair in an answer ("cut \ud83d") is no character, and
// encoding/json gives U+FFFD for it, so two keys could become one. Decode
// keeps it as the three bytes UTF-8 would have for its number, which no
// valid text holds. JSON writes the escape again (Marshal); text and
// every other format write the escape's six characters (ShownText, Shown).

// ErrHalf is JSON that must not escape half of a surrogate pair alone (input:
// it stands for no text UTF-8 can carry).
var ErrHalf = errors.New("half of a surrogate pair")

const halfBytes = 3

// halfAt reports whether a kept half starts at s[i].
func halfAt(s string, i int) bool {
	return s[i] == 0xED && len(s)-i >= halfBytes && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF
}

// nextHalf is where the next kept half of s starts, or -1.
func nextHalf(s string) int {
	for i := strings.IndexByte(s, 0xED); i >= 0 && i < len(s); i++ {
		if halfAt(s, i) {
			return i
		}
	}
	return -1
}

// IsHalf reports whether t starts with a kept half, of halfBytes bytes.
func IsHalf(t []byte) bool {
	return len(t) >= halfBytes && halfAt(string(t[:halfBytes]), 0)
}

// replaceHalves is s with each kept half as with writes it.
func replaceHalves(s string, with func(half string) string) string {
	at := nextHalf(s)
	if at < 0 {
		return s
	}
	var b strings.Builder
	for ; at >= 0; at = nextHalf(s) {
		b.WriteString(s[:at])
		b.WriteString(with(s[at : at+halfBytes]))
		s = s[at+halfBytes:]
	}
	b.WriteString(s)
	return b.String()
}

// halfText is a kept half as JSON escapes it.
func halfText(half string) string {
	return fmt.Sprintf(`\u%04x`, 0xD000|int(half[1]&0x3F)<<6|int(half[2]&0x3F))
}

// ShownText is s with each kept half as the text of its escape.
func ShownText(s string) string { return replaceHalves(s, halfText) }

// GoText is s as a Go program that decoded the answer holds it: U+FFFD for
// each half.
func GoText(s string) string { return replaceHalves(s, func(string) string { return "\uFFFD" }) }

// holdsHalf reports whether a text or a key in v holds a kept half.
func holdsHalf(v any) bool {
	switch t := v.(type) {
	case string:
		return nextHalf(t) >= 0
	case *Object:
		return t != nil && slices.ContainsFunc(t.Keys, func(k string) bool { return nextHalf(k) >= 0 || holdsHalf(t.Values[k]) })
	case map[string]any:
		for k, x := range t {
			if nextHalf(k) >= 0 || holdsHalf(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(t, holdsHalf)
	}
	return false
}

// Shown is v with each kept half in it as the text of its escape, for a
// format that writes no JSON. Every key stays a key of its own.
func Shown(v any) any {
	if !holdsHalf(v) {
		return v
	}
	switch t := v.(type) {
	case string:
		return ShownText(t)
	case *Object:
		o := &Object{Values: make(map[string]any, len(t.Keys))}
		for _, k := range t.Keys {
			name := freeKey(ShownText(k), k, t.Values, o.Values)
			o.Set(name, Shown(t.Values[k]))
			if t.added[k] {
				o.MarkAdded(name)
			}
			if t.floats[k] {
				o.MarkFloat(name)
			}
		}
		return o
	case map[string]any:
		out := make(map[string]any, len(t))
		for _, k := range slices.Sorted(maps.Keys(t)) {
			out[freeKey(ShownText(k), k, t, out)] = Shown(t[k])
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Shown(x)
		}
		return out
	}
	return v
}

// shownKeys is rows with the keys of each as Shown has them: a table's own
// columns are made from them.
func shownKeys(rows []any) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r
		o, ok := asObject(r)
		if !ok || !slices.ContainsFunc(o.Keys, func(k string) bool { return nextHalf(k) >= 0 }) {
			continue
		}
		row := &Object{Values: make(map[string]any, len(o.Keys))}
		for _, k := range o.Keys {
			row.Set(freeKey(ShownText(k), k, o.Values, row.Values), o.Values[k])
		}
		out[i] = row
	}
	return out
}

// freeKey is the name key is shown under: one more backslash in front for
// each other key that is that text already.
func freeKey(name, key string, sets ...map[string]any) string {
	taken := func(m map[string]any) bool { _, ok := m[name]; return ok }
	for name != key && slices.ContainsFunc(sets, taken) {
		name = `\` + name
	}
	return name
}

// Marshal is json.Marshal of a decoded value, each kept half as the escape
// the server wrote.
func Marshal(v any) ([]byte, error) {
	if !holdsHalf(v) {
		return json.Marshal(v)
	}
	return marshal(v)
}

// marshalHalves is marshal of a value that holds a half.
func marshalHalves(v any) ([]byte, error) {
	var buf bytes.Buffer
	add := func(v any) error {
		b, err := marshal(v)
		buf.Write(b)
		return err
	}
	switch t := v.(type) {
	case string:
		buf.WriteByte('"')
		for t != "" {
			at := nextHalf(t)
			if at < 0 {
				at = len(t)
			}
			b, err := marshal(t[:at])
			if err != nil {
				return nil, err
			}
			buf.Write(b[1 : len(b)-1])
			if t = t[at:]; t != "" {
				buf.WriteString(halfText(t))
				t = t[halfBytes:]
			}
		}
		buf.WriteByte('"')
	case []any:
		buf.WriteByte('[')
		for i, x := range t {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := add(x); err != nil {
				return nil, err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		return (&Object{Keys: slices.Sorted(maps.Keys(t)), Values: t}).MarshalJSON()
	case *Object:
		return t.MarshalJSON()
	}
	return buf.Bytes(), nil
}

// unquoteHalves is the text of a JSON string (quotes included) that may
// escape half of a pair alone.
func unquoteHalves(quoted []byte) (string, error) {
	var b strings.Builder
	body := quoted[1 : len(quoted)-1]
	for {
		at := commandspec.NextHalf(body, 0)
		end := at
		if at < 0 {
			end = len(body)
		}
		var s string
		if err := json.Unmarshal(slices.Concat([]byte{'"'}, body[:end], []byte{'"'}), &s); err != nil {
			return "", err
		}
		b.WriteString(s)
		if at < 0 {
			return b.String(), nil
		}
		const escape = len(`\ud83d`)
		code, err := strconv.ParseUint(string(body[at+2:at+escape]), 16, 16)
		if err != nil {
			return "", err
		}
		b.Write([]byte{0xE0 | byte(code>>12), 0x80 | byte(code>>6)&0x3F, 0x80 | byte(code)&0x3F})
		body = body[at+escape:]
	}
}
