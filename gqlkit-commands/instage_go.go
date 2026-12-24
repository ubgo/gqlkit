package commands

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// The input stage's reading of a value Go code gives (see instage.go for
// the contract): a Ctx.Call variable, a default a generator hook set.

// goDepth is how deep a value is read level by level; encoding/json, which
// tells a value that holds itself, reads the rest.
const goDepth = 1000

// goValue is a value the app's Go code gave the variable name as the JSON
// it is: null, bool, string, a number, []any and map[string]any, all of
// them new. A pointer, a struct, a named type, a json.RawMessage reads as
// encoding/json writes it. What JSON cannot hold (a channel, a value that
// holds itself) is an internal error, and text that is not UTF-8, for
// which encoding/json writes U+FFFD without a word, is refused as a
// person's is. Two things stay as they are, for the argument's type to
// decide: a []byte (asJSONText) and a nil slice (no items, where a list
// goes).
func goValue(name string, v any, depth int) (any, error) {
	switch v.(type) {
	case string:
		return v, utf8Var(name, utf8Value(v))
	case nil, bool, int, int64, float64, json.Number:
		return v, nil
	}
	rv := reflect.ValueOf(v)
	if own := writesItself(rv.Type()); depth <= goDepth && !own {
		switch kind := rv.Kind(); {
		case kind == reflect.Pointer && rv.IsNil():
			return nil, nil
		case kind == reflect.Pointer && !writesItself(rv.Type().Elem()):
			return goValue(name, rv.Elem().Interface(), depth+1)
		case kind == reflect.Slice && rv.IsNil():
			return []any(nil), nil
		case kind == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8:
			return rv.Bytes(), nil
		case kind == reflect.Slice:
			return goItems(name, rv, depth)
		case kind == reflect.Map && rv.IsNil():
			return map[string]any(nil), nil
		case kind == reflect.Map && rv.Type().Key().Kind() == reflect.String:
			return goFields(name, rv, depth)
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, internal("the variable %s the app's code gave cannot be written as JSON", codeName(name))
	}
	if err := utf8Var(name, utf8.Valid(raw) && utf8Go(rv)); err != nil {
		return nil, err
	}
	n, err := decodeInput(raw)
	if errors.Is(err, output.ErrHalf) {
		return nil, halfVar(name)
	}
	return n, err
}

func goItems(name string, rv reflect.Value, depth int) (any, error) {
	out := make([]any, rv.Len())
	for i := range out {
		item := rv.Index(i)
		if item.Kind() != reflect.Interface && writesItself(item.Type()) {
			item = item.Addr() // its method may be the pointer's
		}
		n, err := goValue(name, item.Interface(), depth+1)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

func goFields(name string, rv reflect.Value, depth int) (any, error) {
	out := make(map[string]any, rv.Len())
	for it := rv.MapRange(); it.Next(); {
		n, err := goValue(name, it.Value().Interface(), depth+1)
		if err != nil {
			return nil, err
		}
		key := it.Key().String()
		if err := utf8Var(name, utf8Value(key)); err != nil {
			return nil, err
		}
		out[key] = n
	}
	return out, nil
}

// utf8Go is utf8Value of a value encoding/json has written, so it ends.
func utf8Go(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return utf8Value(v.String())
	case reflect.Pointer, reflect.Interface:
		return v.IsNil() || utf8Go(v.Elem())
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return true // written as base64, or by its own method
		}
		for i := range v.Len() {
			if !utf8Go(v.Index(i)) {
				return false
			}
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if !utf8Go(it.Key()) || !utf8Go(it.Value()) {
				return false
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); (f.IsExported() || f.Anonymous) && f.Tag.Get("json") != "-" && !utf8Go(v.Field(i)) {
				return false
			}
		}
	}
	return true
}

// asJSONText is v where any JSON goes, or a custom scalar: a []byte in it
// is the base64 text encoding/json writes. A String, an ID or a number
// takes none: the base64 of a file's bytes is not the text the app meant.
func asJSONText(v any) any {
	switch x := v.(type) {
	case []byte:
		return base64.StdEncoding.EncodeToString(x)
	case []any:
		for i, item := range x {
			x[i] = asJSONText(item)
		}
	case map[string]any:
		for k, item := range x {
			x[k] = asJSONText(item)
		}
	}
	return v
}
