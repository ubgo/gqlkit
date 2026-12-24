package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Object is what the command line gives for an input object: whole as JSON, by
// the flags of its fields, or both for different fields. A field given twice is
// exit 2. It holds unchecked JSON; Check and then Decode make it a Go value.
type Object struct {
	name   string
	fields map[string]any
	// list are the items of a list of JSON, in the place of fields.
	list  []any
	given bool
	// by is the flag that gave the whole object; from are those of its fields.
	by      string
	from    map[string]string
	mayLack []string
}

// NewObject is an object no flag gives whole. name is its path in the request.
func NewObject(name string) *Object {
	return &Object{name: name, fields: map[string]any{}, from: map[string]string{}}
}

// Given is whether the person gave the object or a field of it.
func (o *Object) Given() bool { return o.given }

// Has is whether a field is there, null too. path is below the object.
func (o *Object) Has(path string) bool { return hasAt(o.fields, path) }

// Lacks is whether the object of a field is there, and the field is not.
func (o *Object) Lacks(path string) bool {
	parent, name, _ := cutLast(path)
	in := o.at(parent)
	return in != nil && !hasAt(in, name)
}

func hasAt(o map[string]any, path string) bool {
	name, rest, nested := strings.Cut(path, ".")
	v, has := o[name]
	if !nested || !has {
		return has
	}
	inner, ok := v.(map[string]any)
	return ok && hasAt(inner, rest)
}

// Check runs the generated check of the object's type. set are the fields the
// command sets after it, so that a wrong command line never costs a lookup:
// they may be missing, and are exit 2 when the JSON has them.
func (o *Object) Check(check func(o *Object) error, set ...string) error {
	for _, path := range set {
		if o.Has(path) {
			return usage("%s gives %s.%s, which the command itself fills; leave it out", o.giver(path), o.name, path)
		}
	}
	var stand []string
	for _, path := range append(set, o.mayLack...) {
		parent, name, nested := cutLast(path)
		if o.Has(path) || nested && !o.Has(parent) {
			continue
		}
		in := o.at(parent)
		if in == nil { // null, or no object at all
			return usage("%s gives no object at %s.%s, where the command itself sets %s; leave it out", o.giver(parent), o.name, parent, name)
		}
		stand = append(stand, path)
		in[name] = awaited{}
	}
	err := o.blame(check(o))
	for _, path := range stand {
		parent, name, _ := cutLast(path)
		delete(o.at(parent), name)
	}
	return err
}

// CheckList checks the items of a list of JSON.
func (o *Object) CheckList(item Check) error {
	v, err := CheckList(item).value(o.list, o.name)
	if err == nil {
		o.list, _ = v.([]any)
	}
	return o.blame(err)
}

// blame says which flag gave the JSON a fault is in.
func (o *Object) blame(err error) error {
	var e *Error
	if !o.given || o.by == "" || !errors.As(err, &e) {
		return err
	}
	return usage("%s: %s", o.by, e.Message)
}

// awaited stands in a check for a value the command sets later.
type awaited struct{}

// MayLack says that a required field may be missing in Check without being
// refused when given: it has a flag, and the app gives it when nobody does.
func (o *Object) MayLack(path string) { o.mayLack = append(o.mayLack, path) }

// Decode is a checked object as its generated Go type. A field the type does
// not have is refused: the check would have let it through by mistake.
func Decode[T any](o *Object) (v T, err error) {
	var tree any = o.fields
	if o.list != nil {
		tree = o.list
	}
	return decode[T](tree, o.name)
}

func decode[T any](tree any, name string) (v T, err error) {
	raw, err := output.Marshal(tree)
	if err != nil {
		return v, internal("%s is no JSON: %v", name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, internal("%s does not fit its type: %v", name, err)
	}
	return v, nil
}

func cutLast(path string) (parent, name string, nested bool) {
	at := strings.LastIndex(path, ".")
	if at < 0 {
		return "", path, false
	}
	return path[:at], path[at+1:], true
}

// at is the object at a path that has one; the whole for "".
func (o *Object) at(path string) map[string]any {
	if path == "" {
		return o.fields
	}
	in, _ := valueAt(o.fields, path).(map[string]any)
	return in
}

// valueAt is what stands at a path of plain maps, nil where nothing does.
func valueAt(v any, path string) any {
	for _, name := range strings.Split(path, ".") {
		o, _ := v.(map[string]any)
		v = o[name]
	}
	return v
}

// giver is the flag that gave what stands at path.
func (o *Object) giver(path string) string {
	for path != "" {
		if by, ok := o.from[path]; ok {
			return by
		}
		path, _, _ = cutLast(path)
	}
	return cmpText(o.by, "the command line")
}

// put puts what the flag from gave at path.
func (o *Object) put(path string, x any, from string) error {
	if o.Has(path) {
		return usage("%s and %s both give %s.%s; keep one", o.giver(path), from, o.name, path)
	}
	x, err := plainOf(x)
	if err != nil {
		return internal("%s: %v", from, err)
	}
	in, names := o.fields, strings.Split(path, ".")
	for i, name := range names[:len(names)-1] {
		v, has := in[name]
		if !has {
			v = map[string]any{}
			in[name] = v
		}
		inner, ok := v.(map[string]any)
		if !ok {
			at := strings.Join(names[:i+1], ".")
			return usage("%s gives no object at %s.%s, and %s gives a field of it", o.giver(at), o.name, at, from)
		}
		in = inner
	}
	in[names[len(names)-1]] = x
	o.given, o.from[path] = true, from
	return nil
}

// plainOf is a flag's value as decoded JSON: an ID is a text there.
func plainOf(v any) (any, error) {
	raw, err := output.Marshal(v)
	if err != nil {
		return nil, errors.New("the value is no JSON")
	}
	x, err := output.Decode(raw)
	return output.Plain(x), err
}
