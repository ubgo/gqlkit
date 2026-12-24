package commandspec

import (
	"encoding/json"
	"fmt"
	"reflect"
	"unicode/utf8"
)

// texts refuses text in the list that is not UTF-8: JSON carries only UTF-8,
// and Go's encoder puts U+FFFD for every other byte without a word, so
// another text than the app's would be sent. What is only shown (onlyShown)
// is left alone: it comes from the API's schema, which need not be the app's.
func (ck *checker) texts() {
	for i, c := range ck.list.Commands {
		at := "command " + c.Name + ": "
		if !utf8.ValidString(c.Name) {
			at = fmt.Sprintf("Commands[%d].", i)
		}
		ck.text(at, c)
	}
	rest := *ck.list
	rest.Commands = nil
	ck.text("", &rest)
}

func (ck *checker) text(at string, v any) {
	if path, bad := NotUTF8(v); bad {
		ck.bad("%s%s is not UTF-8 text; convert it first (text not shown)", at, path)
	}
}

// NotUTF8 finds a text in v, at any depth (a field, an item, a key, raw
// JSON), that is not UTF-8, and says where: "Default", "Args[2].Choices[0]".
func NotUTF8(v any) (path string, bad bool) { return notUTF8(reflect.ValueOf(v), 0) }

// maxTextDepth ends the search in a value that holds itself.
const maxTextDepth = 64

func notUTF8(v reflect.Value, depth int) (string, bool) {
	if !v.IsValid() || depth > maxTextDepth {
		return "", false
	}
	switch v.Kind() {
	case reflect.String:
		return "", !utf8.ValidString(v.String())
	case reflect.Pointer, reflect.Interface:
		return notUTF8(v.Elem(), depth+1)
	case reflect.Slice, reflect.Array:
		if raw, ok := v.Interface().(json.RawMessage); ok {
			return "", !utf8.Valid(raw) || HalfPair(raw)
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return "", false // bytes, which JSON writes as base64
		}
		for i := range v.Len() {
			if p, bad := notUTF8(v.Index(i), depth+1); bad {
				return joinPlace(fmt.Sprintf("[%d]", i), p), true
			}
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if _, bad := notUTF8(k, depth+1); bad {
				return "[a key]", true
			}
			if p, bad := notUTF8(v.MapIndex(k), depth+1); bad {
				return joinPlace(fmt.Sprintf("[%q]", fmt.Sprint(k)), p), true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() || onlyShown(v, f.Name) {
				continue
			}
			if p, bad := notUTF8(v.Field(i), depth+1); bad {
				return joinPlace(f.Name, p), true
			}
		}
	}
	return "", false
}

// onlyShown reports whether a field of the list's own types is text of the
// schema that help shows and no run sends or compares.
func onlyShown(in reflect.Value, field string) bool {
	if in.Type().PkgPath() != reflect.TypeFor[List]().PkgPath() {
		return false
	}
	switch field {
	case "Doc", "Summary", "Examples":
		return true
	case "Default":
		switch t := in.Interface().(type) {
		case Arg:
			return !t.SendDefault
		case InputField:
			return true
		}
	}
	return false
}

// joinPlace is a place and one inside it: Args and [2] are Args[2].
func joinPlace(at, in string) string {
	if in == "" || in[0] == '[' {
		return at + in
	}
	return at + "." + in
}
