package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

var (
	secretType = reflect.TypeFor[Secret]()
	rawType    = reflect.TypeFor[json.RawMessage]()
)

// encode is v as a decoded JSON value, with what as gives in the place of every
// Secret. It is encoding/json, but for types that hold a Secret or a list. These
// it walks itself: Secret hides from encoding/json, and a nil slice is an empty
// list here, not null.
func encode(v reflect.Value, as func(Secret) any) (any, error) {
	if !v.IsValid() {
		return nil, nil
	}
	t := v.Type()
	if t == secretType {
		x := as(v.Interface().(Secret))
		err, _ := x.(error)
		return x, err
	}
	if !walked(t, nil) {
		raw, err := output.Marshal(v.Interface())
		if err != nil {
			return nil, err
		}
		return output.Decode(raw)
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil, nil
		}
		return encode(v.Elem(), as)
	case reflect.Slice, reflect.Array:
		list := make([]any, v.Len())
		for i := range list {
			x, err := encode(v.Index(i), as)
			if err != nil {
				return nil, err
			}
			list[i] = x
		}
		return list, nil
	case reflect.Map:
		o := &output.Object{Values: map[string]any{}}
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(keyText(a), keyText(b)) })
		for _, k := range keys {
			x, err := encode(v.MapIndex(k), as)
			if err != nil {
				return nil, err
			}
			name := keyText(k)
			if s, ok := k.Interface().(Secret); ok {
				name = fmt.Sprint(as(s))
				for n, plain := 2, name; o.Values[name] != nil; n++ {
					name = fmt.Sprintf("%s:%d", plain, n) // two secrets look alike, and each has its value
				}
			}
			o.Set(name, x)
		}
		return output.Sorted(o), nil
	case reflect.Struct:
		if o, ok := v.Interface().(optional); ok {
			return encode(o.held(), as)
		}
		o := &output.Object{Values: map[string]any{}}
		return o, encodeFields(o, v, as)
	}
	return nil, fmt.Errorf("a %s cannot hold a secret", t)
}

// keyText is a map's key, and of a secret its text: only to order them.
func keyText(k reflect.Value) string {
	if s, ok := k.Interface().(Secret); ok {
		return s.text
	}
	return fmt.Sprint(k.Interface())
}

// optional is an Opt of any type.
type optional interface{ held() reflect.Value }

func (o Opt[T]) held() reflect.Value { return reflect.ValueOf(o.value) }

func encodeFields(o *output.Object, v reflect.Value, as func(Secret) any) error {
	for i := range v.NumField() {
		f := v.Type().Field(i)
		tag := f.Tag.Get("json")
		name, options, _ := strings.Cut(tag, ",")
		switch {
		case f.Anonymous && name == "" && reflect.Indirect(v.Field(i)).Kind() == reflect.Struct:
			if err := encodeFields(o, reflect.Indirect(v.Field(i)), as); err != nil {
				return err
			}
			continue
		case !f.IsExported(), tag == "-", leftOut(v.Field(i), options):
			continue
		case name == "":
			name = f.Name
		}
		x, err := encode(v.Field(i), as)
		if err != nil {
			return err
		}
		o.Set(name, x)
	}
	return nil
}

// leftOut is what the tags omitzero and omitempty say of a field.
func leftOut(v reflect.Value, options string) bool {
	if strings.Contains(options, "omitzero") {
		if v.Kind() == reflect.Pointer && v.IsNil() {
			return true // an IsZero of its type would panic
		}
		if z, ok := v.Interface().(interface{ IsZero() bool }); ok {
			return z.IsZero()
		}
		return v.IsZero()
	}
	if !strings.Contains(options, "omitempty") {
		return false
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Map, reflect.Array, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	}
	return v.IsZero()
}

// walked is whether encode walks a type itself.
func walked(t reflect.Type, seen map[reflect.Type]bool) bool {
	switch {
	case t == rawType, t == reflect.TypeFor[[]byte]():
		return false
	case holdsSecretType(t, nil), t.Implements(reflect.TypeFor[optional]()):
		return true
	case t.Implements(reflect.TypeFor[json.Marshaler]()):
		return false // it says itself how it is written
	}
	if t.Kind() == reflect.Slice {
		return true
	}
	if seen[t] {
		return false
	}
	if seen == nil {
		seen = map[reflect.Type]bool{}
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Array, reflect.Map:
		return walked(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			if walked(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

// holdsSecretType is whether a value of the type may hold a Secret; seen are
// the types asked already, since a type may hold itself.
func holdsSecretType(t reflect.Type, seen map[reflect.Type]bool) bool {
	if t == secretType || t.Kind() == reflect.Interface {
		return true
	}
	if seen[t] || t == rawType {
		return false
	}
	if seen == nil {
		seen = map[reflect.Type]bool{}
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Map:
		return holdsSecretType(t.Key(), seen) || holdsSecretType(t.Elem(), seen)
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return holdsSecretType(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			if holdsSecretType(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

// body is the variables of a request with real values: the one place that
// reveals them to a server.
func body[V any](vars V) (*output.Object, error) {
	v, err := encode(reflect.ValueOf(vars), Secret.sent)
	if e := (*Error)(nil); errors.As(err, &e) {
		return nil, err // a secret that could not be read
	}
	if err != nil {
		return nil, internal("the variables are no JSON: %v", err)
	}
	o, ok := v.(*output.Object)
	if !ok {
		return nil, internal("the variables are no object")
	}
	return o, nil
}
