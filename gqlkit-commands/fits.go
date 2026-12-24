package commands

import (
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// misfit says where a decoded answer cannot be read into a Go type: a field that
// is missing or null and may not be, or a value of another kind. Go would read
// the first as an empty value without a word. "" is a fit.
//
// A field may be null where its type is a pointer or its tag says omitzero.
func misfit(v any, t reflect.Type, at string) string {
	wrong := func(kind string) string { return at + " is " + kindOf(v) + ", and must be " + kind }
	if t.Kind() == reflect.Pointer {
		if v == nil {
			return ""
		}
		return misfit(v, t.Elem(), at)
	}
	switch {
	case t == rawType, t == secretType && v != nil: // a secret is hidden whatever it is
		return ""
	case v == nil:
		return at + " is null, and must not be"
	case t == reflect.TypeFor[ID]():
		if _, ok := v.(json.Number); ok {
			return ""
		}
	case t == reflect.TypeFor[json.Number]():
		if _, ok := v.(json.Number); !ok {
			return wrong("a number")
		}
		return ""
	}
	return misfitKind(v, t, at, wrong)
}

// misfitAnswer is misfit of a whole answer. JSON of any shape may be null inside
// a list; where the answer itself may be, Operation.NullAnswer says so.
func misfitAnswer(v any, t reflect.Type) string {
	if v == nil && t == rawType {
		return "data is null, and must not be"
	}
	return misfit(v, t, "data")
}

// misfitKind is misfit of a value that is there, by the kind of its Go type.
func misfitKind(v any, t reflect.Type, at string, wrong func(kind string) string) string {
	switch t.Kind() {
	case reflect.String:
		if _, ok := v.(string); !ok {
			return wrong("a text")
		}
	case reflect.Bool:
		if _, ok := v.(bool); !ok {
			return wrong("true or false")
		}
	case reflect.Int:
		n, _ := v.(json.Number)
		if i, ok := new(big.Int).SetString(n.String(), 10); !ok || !i.IsInt64() {
			return wrong("a whole number")
		}
	case reflect.Slice:
		list, ok := v.([]any)
		if !ok {
			return wrong("a list")
		}
		for i, x := range list {
			if x == nil && t.Elem().Kind() == reflect.Slice {
				continue
			}
			if why := misfit(x, t.Elem(), fmt.Sprintf("%s[%d]", at, i)); why != "" {
				return why
			}
		}
	case reflect.Struct:
		o, ok := v.(*output.Object)
		if !ok {
			return wrong("an object")
		}
		return misfitField(o, t, at)
	}
	return ""
}

func misfitField(o *output.Object, t reflect.Type, at string) string {
	for i := range t.NumField() {
		f := t.Field(i)
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		x, has := o.Values[name]
		nullable := strings.Contains(options, "omitzero")
		switch {
		case nullable && x == nil:
			continue
		case !has:
			return at + " has no field " + name
		case x == nil && f.Type == rawType:
			return at + "." + name + " is null, and must not be"
		}
		if why := misfit(x, f.Type, at+"."+name); why != "" {
			return why
		}
	}
	return ""
}

func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "a text"
	case bool:
		return "true or false"
	case []any:
		return "a list"
	case *output.Object:
		return "an object"
	}
	return "a number"
}

// readInto is a decoded answer as its Go type, its secret fields sealed with
// whether they may be shown.
func readInto[R any](v any, secrets []SecretField, show bool) (out R, err error) {
	if why := misfitAnswer(v, reflect.TypeFor[R]()); why != "" {
		return out, wrongAnswer(why)
	}
	for _, f := range secrets {
		v = eachSecret(v, f, func(x any, public bool) any { return seal(x, show, public) })
	}
	raw, err := output.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		return out, wrongAnswer(err.Error())
	}
	return out, nil
}

// seal is what Secret.UnmarshalJSON reads, for each item of a list by itself: its
// type is a list of Secret, however deep.
func seal(v any, open, public bool) any {
	if list, ok := v.([]any); ok {
		out := make([]any, len(list))
		for i, x := range list {
			out[i] = seal(x, open, public)
		}
		return out
	}
	return &output.Object{Keys: []string{"$secret", "$open", "$public"}, Values: map[string]any{"$secret": v, "$open": open, "$public": public}}
}

func wrongAnswer(why string) *Error {
	return &Error{Code: CodeAPIError, Message: "the answer is not what was asked for: " + why, Exit: ExitAPIError}
}
