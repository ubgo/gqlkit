// Package output writes an answer in a format: JSON, YAML, a table, a template,
// key-value lines or a function of the app. Answers keep the order of their
// keys and every digit of their numbers.
package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// Object is a JSON object that keeps the order of its keys.
type Object struct {
	Keys   []string
	Values map[string]any
}

// Set sets a key; a new one comes last.
func (o *Object) Set(k string, v any) {
	if _, ok := o.Values[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	if o.Values == nil {
		o.Values = map[string]any{}
	}
	o.Values[k] = v
}

// MarshalJSON writes the keys in order.
func (o *Object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.Keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := Marshal(k)
		if err != nil {
			return nil, err
		}
		value, err := Marshal(o.Values[k])
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Marshal is json.Marshal that leaves <, > and & as they are.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Decode reads one JSON value: *Object, []any, string, bool, nil and
// json.Number.
func Decode(raw []byte) (any, error) { return decodeAll(raw, false) }

// DecodeOnce is Decode that refuses an object with a key twice: one of its two
// values would be lost without a word.
func DecodeOnce(raw []byte) (any, error) { return decodeAll(raw, true) }

func decodeAll(raw []byte, once bool) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := decode(dec, once)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("there is more after the JSON value")
	}
	return v, nil
}

func decode(dec *json.Decoder, once bool) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		o := &Object{Values: map[string]any{}}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := decode(dec, once)
			if err != nil {
				return nil, err
			}
			name, _ := k.(string)
			if _, has := o.Values[name]; has && once {
				return nil, fmt.Errorf("the key %q stands twice in one object", name)
			}
			o.Set(name, v)
		}
		_, err := dec.Token()
		return o, err
	case json.Delim('['):
		list := []any{}
		for dec.More() {
			v, err := decode(dec, once)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		_, err := dec.Token()
		return list, err
	}
	return tok, nil
}

// Plain is v with plain maps, as jq takes it. Numbers keep their digits.
func Plain(v any) any { return plain(v, func(n json.Number) any { return n }) }

func plain(v any, number func(json.Number) any) any {
	switch t := v.(type) {
	case *Object:
		return plain(t.Values, number)
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			m[k] = plain(x, number)
		}
		return m
	case []any:
		list := make([]any, len(t))
		for i, x := range t {
			list[i] = plain(x, number)
		}
		return list
	case json.Number:
		return number(t)
	}
	return v
}

// asObject is an object, a plain one (what jq gives) with its keys sorted.
func asObject(v any) (*Object, bool) {
	switch t := v.(type) {
	case *Object:
		return t, true
	case map[string]any:
		return &Object{Keys: slices.Sorted(maps.Keys(t)), Values: t}, true
	}
	return nil, false
}

// At is what stands at a path of fields in an object; v itself for "" and nil
// where nothing does.
func At(v any, path string) any {
	for name := range strings.SplitSeq(path, ".") {
		if path == "" {
			return v
		}
		obj, ok := asObject(v)
		if !ok {
			return nil
		}
		v = obj.Values[name]
	}
	return v
}

// ListAt are the items at a path of fields that goes through lists
// ("edges.node"). A null list has none; ok is false where there is no list.
func ListAt(v any, path string) (items []any, ok bool) {
	name, rest, _ := strings.Cut(path, ".")
	switch t := v.(type) {
	case nil:
		return nil, true
	case []any:
		if path == "" {
			return t, true
		}
		for _, x := range t {
			items = append(items, At(x, path)) // a null on the way is a null item
		}
		return items, true
	}
	obj, is := asObject(v)
	if !is || path == "" {
		return nil, false
	}
	return ListAt(obj.Values[name], rest)
}

// Sorted is o with its keys in order.
func Sorted(o *Object) *Object { slices.Sort(o.Keys); return o }

// Ordered is a value with plain maps, as jq gives it, as Objects.
func Ordered(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Ordered(x)
		}
		return out
	case map[string]any:
		o, _ := asObject(t)
		return Ordered(o)
	case *Object:
		out := &Object{}
		for _, k := range t.Keys {
			out.Set(k, Ordered(t.Values[k]))
		}
		return out
	}
	return v
}
