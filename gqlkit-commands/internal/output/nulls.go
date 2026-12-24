package output

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// A list the server sends as null (Go's nil slice) holds no items. A plain
// path reads it so; jq has no items of null and fails. A path that needs jq
// is run again with the null lists its items come from as empty ones, so
// [.rows[] | select(.live)] gives what .rows gives. A null inside an item
// (.tags) stays null: it is the item's value, and the path's to read.

// withoutNulls is what the jq path gives over v (Exact) with the null lists
// it takes items of empty; ok is false where that is no way out of err.
func withoutNulls(v any, path string, err error) (res []any, ok bool) {
	if why := (*jqx.Error)(nil); errors.As(err, &why) && why.Raised() {
		return nil, false // the expression's own error
	}
	if v == nil {
		return nil, true
	}
	shape := Shape(v)
	outer := jqshape.Lists(path, shape)
	names := slices.Clone(outer)
	for _, name := range jqshape.CountedBy(path, shape, "") {
		if strings.Contains(name, "[]") {
			names = append(names, name)
		}
	}
	v, filled := Clone(v), false
	for _, name := range names {
		var did bool
		v, did = emptyAt(v, strings.Split(strings.TrimPrefix(name, "."), "."))
		filled = filled || did
	}
	if !filled {
		return nil, false
	}
	res, err = jqx.Run(path, v, nil)
	return res, err == nil
}

// emptyAt is v with an empty list at a path of field names ("groups[]",
// "rows") wherever it holds null there, or on the way.
func emptyAt(v any, path []string) (out any, did bool) {
	name, each := path[0], false
	for strings.HasSuffix(name, "[]") {
		name, each = strings.TrimSuffix(name, "[]"), true
	}
	if v == nil {
		v = map[string]any{}
	}
	o, isObject := v.(map[string]any)
	if !isObject {
		return v, false
	}
	x := o[name]
	switch list, isList := x.([]any); {
	case x == nil && (each || len(path) == 1):
		o[name], did = []any{}, true
	case len(path) == 1:
	case each && isList:
		did = emptyEach(list, path[1:])
	case !each:
		o[name], did = emptyAt(x, path[1:])
	}
	return o, did
}

// emptyEach is emptyAt of every item of a list, those of its lists included.
func emptyEach(list []any, path []string) (did bool) {
	for i, x := range list {
		var one bool
		if inner, isList := x.([]any); isList {
			one = emptyEach(inner, path)
		} else {
			list[i], one = emptyAt(x, path)
		}
		did = did || one
	}
	return did
}

// Shape is what jqshape reads of a value in hand (Plain or Exact), its
// objects and lists by name: a list's items as all of them together, and a
// null, or a field that is not there, as a list or an object that may have
// been there.
func Shape(v any) *jqshape.Value { return shapeOf("", []any{v}) }

func shapeOf(name string, values []any) *jqshape.Value {
	var items []any
	var objects []map[string]any
	kind := jqshape.Unknown
	isList, scalar := false, false
	for _, v := range values {
		switch t := v.(type) {
		case nil:
			continue
		case []any:
			isList, items = true, append(items, t...)
			continue
		case map[string]any:
			objects = append(objects, t)
			continue
		case string:
			kind = jqshape.Text
		case bool:
			kind = jqshape.Bool
		case float64, int, json.Number:
			kind = jqshape.Number
		}
		scalar = true
	}
	switch {
	case isList:
		return &jqshape.Value{Kind: jqshape.List, Name: name, Elem: shapeOf(name+"[]", items)}
	case scalar:
		return &jqshape.Value{Kind: kind, Name: name, Scalar: true}
	}
	field := func(f string) *jqshape.Value {
		var of []any
		for _, o := range objects {
			of = append(of, o[f])
		}
		return shapeOf(name+"."+f, of)
	}
	if len(objects) == 0 {
		return &jqshape.Value{Kind: jqshape.List, Name: name, Elem: jqshape.Any, Field: field}
	}
	all := map[string]bool{}
	for _, o := range objects {
		for k := range o {
			all[k] = true
		}
	}
	keys := func() []string { return slices.Sorted(maps.Keys(all)) }
	return &jqshape.Value{Kind: jqshape.Object, Name: name, Field: field, Fields: keys, Keys: keys}
}
