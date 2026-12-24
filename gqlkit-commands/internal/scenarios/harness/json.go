package harness

import (
	"bytes"
	"encoding/json"
	"reflect"
)

// OrderedMap is a JSON object that keeps the order of its keys.
type OrderedMap []Entry

// Entry is one key of an OrderedMap.
type Entry struct {
	Key   string
	Value any
}

// Set sets a key, in its old place when it has one.
func (m *OrderedMap) Set(k string, v any) {
	for i := range *m {
		if (*m)[i].Key == k {
			(*m)[i].Value = v
			return
		}
	}
	*m = append(*m, Entry{k, v})
}

func (m OrderedMap) get(k string) (any, bool) {
	for _, kv := range m {
		if kv.Key == k {
			return kv.Value, true
		}
	}
	return nil, false
}

// MarshalJSON writes the keys in order.
func (m OrderedMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(kv.Key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(kv.Value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// decodeExact reads JSON and keeps every digit of its numbers.
func decodeExact(b []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(into)
}

func compactJSON(raw json.RawMessage) string {
	// No variables may be sent as null, as {} or not at all.
	if len(raw) == 0 || string(raw) == "{}" {
		return "null"
	}
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}

// sameJSON compares two JSON values, numbers digit for digit, however their
// characters are escaped.
func sameJSON(a, b string) bool {
	var x, y any
	if decodeExact([]byte(a), &x) != nil || decodeExact([]byte(b), &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
