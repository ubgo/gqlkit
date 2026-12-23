package commandspec

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const latin1 = "caf\xe9"

// eachText calls fn once for every text v can hold, at any depth, with a
// place filled for it: a nil pointer, an empty slice and an empty map get
// one entry of their own. set puts a text there and back.
func eachText(v reflect.Value, path string, depth int, fn func(path string, shown bool, set func(string) (undo func()))) {
	if depth > 12 {
		return
	}
	switch v.Kind() {
	case reflect.String:
		fn(path, false, func(s string) func() {
			old := v.String()
			v.SetString(s)
			return func() { v.SetString(old) }
		})
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
			defer v.SetZero()
		}
		eachText(v.Elem(), path, depth+1, fn)
	case reflect.Interface:
		if v.NumMethod() > 0 {
			return
		}
		old := v.Interface()
		for _, make := range map[string]func(s string) any{
			"":       func(s string) any { return s },
			"[0]":    func(s string) any { return []any{s} },
			".a[1]":  func(s string) any { return map[string]any{"a": []string{"x", s}} },
			"[key]":  func(s string) any { return map[string]any{s: 1} },
			" raw":   func(s string) any { return json.RawMessage(`"` + s + `"`) },
			".Doc":   func(s string) any { return struct{ Doc string }{s} },
			" ptr":   func(s string) any { return &s },
			" typed": func(s string) any { return []struct{ In map[string]*string }{{map[string]*string{"k": &s}}} },
		} {
			fn(path, false, func(s string) func() {
				v.Set(reflect.ValueOf(make(s)))
				return func() {
					if v.SetZero(); old != nil {
						v.Set(reflect.ValueOf(old))
					}
				}
			})
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		if v.Len() == 0 {
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			defer v.SetZero()
		}
		eachText(v.Index(0), path+"[0]", depth+1, fn)
	case reflect.Map:
		old := v.Interface()
		one := reflect.New(v.Type().Elem()).Elem()
		put := func(key string) {
			m := reflect.MakeMap(v.Type())
			m.SetMapIndex(reflect.ValueOf(key).Convert(v.Type().Key()), one)
			v.Set(m)
		}
		if v.Type().Key().Kind() == reflect.String {
			fn(path+"[key]", false, func(s string) func() { put(s); return func() { v.Set(reflect.ValueOf(old)) } })
			eachText(one, path+"[k]", depth+1, func(p string, shown bool, set func(string) func()) {
				fn(p, shown, func(s string) func() {
					undo := set(s)
					put("k")
					return func() { undo(); v.Set(reflect.ValueOf(old)) }
				})
			})
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			shown := f.Name == "Doc" || f.Name == "Summary" || f.Name == "Examples" || v.Type() == reflect.TypeFor[InputField]() && f.Name == "Default"
			eachText(v.Field(i), path+"."+f.Name, depth+1, func(p string, in bool, set func(string) func()) {
				fn(p, shown || in, set)
			})
		}
	}
}

// Blind test 7, the rest of I7 (class guard): a Latin-1 text an app sets
// was written to the list as U+FFFD and sent so, with exit 0, where the same
// text on the command line is refused. Every text the list's types have, at
// any depth, key or value, also in a default of any Go type, is refused by
// name, the text never shown; what only help shows, which comes from the
// API's schema, is taken as before.
func TestEveryTextOfTheListIsUTF8(t *testing.T) {
	t.Parallel()
	n := 0
	l := &List{}
	eachText(reflect.ValueOf(l).Elem(), "", 0, func(path string, shown bool, set func(string) func()) {
		n++
		undo := set(latin1)
		defer undo()
		for _, c := range l.Commands {
			for _, a := range c.Args {
				a.SendDefault = true
			}
		}
		ck := &checker{list: l}
		ck.texts()
		switch {
		case shown && len(ck.errs) > 0:
			t.Errorf("%s is only shown and refused: %v", path, ck.errs)
		case !shown && (len(ck.errs) == 0 || !strings.Contains(ck.errs[0].Error(), "is not UTF-8 text")):
			t.Errorf("%s: %v", path, ck.errs)
		case !shown && strings.Contains(ck.errs[0].Error(), "caf"):
			t.Errorf("%s shows the text: %v", path, ck.errs)
		}
	})
	if n < 150 {
		t.Errorf("only %d places tried", n)
	}
	t.Logf("%d places", n)
	// A default the server applies is not sent, so it is only shown.
	ck := &checker{list: &List{Commands: []*Command{{Name: "a", Args: []*Arg{{Name: "x", Default: latin1}}}}}}
	if ck.texts(); len(ck.errs) > 0 {
		t.Errorf("a schema's default: %v", ck.errs)
	}
}
