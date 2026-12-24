// Package output writes a command's answer in the selected format (json,
// yaml, table, keyvalue, lines, template, go) and masks secret fields.
//
// Answers are decoded with object key order kept (Object), so JSON and YAML
// print fields in the order the server sent them, which is the schema's
// selection order.
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Object is a JSON object that keeps its key order.
type Object struct {
	Keys   []string
	Values map[string]any
	// added are the keys no document describes (MarkAdded).
	added map[string]bool
	// floats are the keys whose schema type is Float (MarkFloat).
	floats map[string]bool
}

// MarkFloat marks a key as a Float (or a list of them) by its schema type,
// so Plain gives a float64 for it whatever number it holds.
func (o *Object) MarkFloat(k string) {
	if o.floats == nil {
		o.floats = map[string]bool{}
	}
	o.floats[k] = true
}

// MarkAdded marks a key as one no document describes (an after hook added
// it), so MaskAdded masks it, and what it holds, by name.
func (o *Object) MarkAdded(k string) {
	if o.added == nil {
		o.added = map[string]bool{}
	}
	o.added[k] = true
}

// Get returns a key's value.
func (o *Object) Get(k string) (any, bool) {
	v, ok := o.Values[k]
	return v, ok
}

// Set sets a key, appending it when new.
func (o *Object) Set(k string, v any) {
	if _, ok := o.Values[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	o.Values[k] = v
}

// RenameAt puts the value of the i-th key under another name, in its place;
// to is not a key of o yet.
func (o *Object) RenameAt(i int, to string) {
	from := o.Keys[i]
	o.Keys[i], o.Values[to] = to, o.Values[from]
	delete(o.Values, from)
	if o.added[from] {
		delete(o.added, from)
		o.MarkAdded(to)
	}
}

// Keep drops every key keep does not report, and reports whether one was.
func (o *Object) Keep(keep func(key string) bool) (dropped bool) {
	kept := make([]string, 0, len(o.Keys))
	for _, k := range o.Keys {
		if keep(k) {
			kept = append(kept, k)
			continue
		}
		delete(o.Values, k)
		dropped = true
	}
	o.Keys = kept
	return dropped
}

// MarshalJSON writes the keys in order.
func (o *Object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.Keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		vb, err := marshal(o.Values[k])
		if err != nil {
			return nil, err
		}
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// marshal is Marshal without HTML escaping.
func marshal(v any) ([]byte, error) {
	if holdsHalf(v) {
		return marshalHalves(v)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Decode reads JSON keeping object key order. Numbers stay json.Number so
// large ids are not rounded, and half of a surrogate pair stays one
// (halves.go).
func Decode(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	r := &tokens{Decoder: dec}
	if commandspec.HalfPair(raw) {
		r.raw = raw
	}
	v, err := decodeValue(r)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, reason("unexpected data after the JSON value")
	}
	return v, nil
}

// tokens gives the tokens of a JSON text; raw is the text when it escapes
// half of a surrogate pair, which the decoder would give as U+FFFD.
type tokens struct {
	*json.Decoder
	raw []byte
}

func (r *tokens) Token() (json.Token, error) {
	from := r.InputOffset()
	tok, err := r.Decoder.Token()
	if _, text := tok.(string); err != nil || !text || r.raw == nil {
		return tok, err
	}
	quoted := r.raw[from:r.InputOffset()]
	return unquoteHalves(quoted[bytes.IndexByte(quoted, '"'):])
}

func decodeValue(dec *tokens) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := &Object{Values: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("unexpected %v", t)
	default:
		return t, nil
	}
}

// floats is Plain of a Float field's value: each number a float64.
func floats(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = floats(x)
		}
		return out
	case json.Number:
		f, _ := t.Float64() // an infinity past what a float64 holds
		return f
	}
	return Plain(v)
}

// Plain turns an ordered value into plain maps and numbers (jqx.Number, a
// float64 for each number of a Float field), the shape gojq and column
// functions take.
func Plain(v any) any { return plain(v, jqx.Number) }

// Kept is Plain with a decimal number a float64 would round kept as the
// server wrote it (a json.Number): what a lookup finds is sent with every
// digit.
func Kept(v any) any {
	return plain(v, func(n json.Number) any {
		x := jqx.Number(n)
		f, isFloat := x.(float64)
		if !isFloat {
			return x
		}
		sent, ok := NumberKey(n.String())
		if held, _ := NumberKey(strconv.FormatFloat(f, 'g', -1, 64)); ok && held != sent {
			return n
		}
		return x
	})
}

func plain(v any, number func(json.Number) any) any {
	switch t := v.(type) {
	case *Object:
		m := make(map[string]any, len(t.Keys))
		for _, k := range t.Keys {
			if m[k] = plain(t.Values[k], number); t.floats[k] {
				m[k] = floats(t.Values[k])
			}
		}
		return m
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = plain(x, number)
		}
		return out
	case json.Number:
		return number(t)
	}
	return v
}

// Exact is Plain with every number kept as the server wrote it (a
// json.Number): the shape --jq and the formats' paths read, so a value
// they print keeps its digits (98765432109876543210, 1.2345678901234567890123,
// 1e21). Plain stays for Go functions (a column's Func), which take
// float64 numbers.
func Exact(v any) any {
	switch t := v.(type) {
	case *Object:
		m := make(map[string]any, len(t.Keys))
		for _, k := range t.Keys {
			m[k] = Exact(t.Values[k])
		}
		return m
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Exact(x)
		}
		return out
	}
	return v
}

// Clone deep-copies an ordered value.
func Clone(v any) any {
	switch t := v.(type) {
	case *Object:
		o := &Object{Keys: append([]string(nil), t.Keys...), Values: make(map[string]any, len(t.Values)), added: t.added, floats: t.floats}
		for k, x := range t.Values {
			o.Values[k] = Clone(x)
		}
		return o
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Clone(x)
		}
		return out
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			m[k] = Clone(x)
		}
		return m
	}
	return v
}
