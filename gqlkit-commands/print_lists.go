package commands

import (
	"encoding"
	"encoding/json"
	"reflect"
	"strings"
)

// A Go list that was never filled is nil, and JSON writes a nil one as
// null. A handler that finds nothing prints an empty list, whichever way it
// made it, so what reads the output (a loop, jq's .[]) works on the empty
// day too.

// withLists is v, a value a handler prints, with every nil slice that JSON
// would write as null an empty one: v itself, in a struct's field, a map or
// a list. v is not changed. A type that writes its own JSON does as it
// likes, and []byte is a text.
func withLists(v any) any {
	if v == nil {
		return nil
	}
	out := reflect.New(reflect.TypeOf(v)).Elem()
	out.Set(reflect.ValueOf(v))
	fillLists(out, 0)
	return out.Interface()
}

// maxListDepth ends the walk of a value that holds itself, which JSON
// refuses with its own words.
const maxListDepth = 100

var (
	jsonWriter = reflect.TypeFor[json.Marshaler]()
	textWriter = reflect.TypeFor[encoding.TextMarshaler]()
)

// fillLists fills the lists of v, a copy that can be set; what v points to
// or shares is copied before it is changed.
func fillLists(v reflect.Value, depth int) {
	t := v.Type()
	if depth > maxListDepth || writesItself(t) {
		return
	}
	each := func(from reflect.Value) reflect.Value {
		to := reflect.New(from.Type()).Elem()
		to.Set(from)
		fillLists(to, depth+1)
		return to
	}
	switch v.Kind() {
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return
		}
		out := reflect.MakeSlice(t, v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(each(v.Index(i)))
		}
		v.Set(out)
	case reflect.Array:
		for i := range v.Len() {
			fillLists(v.Index(i), depth+1)
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		out := reflect.MakeMapWithSize(t, v.Len())
		for k, x := range v.Seq2() {
			out.SetMapIndex(k, each(x))
		}
		v.Set(out)
	case reflect.Interface:
		if !v.IsNil() {
			v.Set(each(v.Elem()))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			out := reflect.New(t.Elem())
			out.Elem().Set(v.Elem())
			fillLists(out.Elem(), depth+1)
			v.Set(out.Convert(t))
		}
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			_, opts, _ := strings.Cut(tag, ",")
			switch {
			case tag == "-" || strings.Contains(opts, "omitzero"): // left out while nil
			case f.IsExported() || f.Anonymous && f.Type.Kind() == reflect.Struct:
				fillLists(v.Field(i), depth+1)
			}
		}
	}
}

func writesItself(t reflect.Type) bool {
	p := reflect.PointerTo(t)
	return t.Kind() != reflect.Interface && (p.Implements(jsonWriter) || p.Implements(textWriter))
}
