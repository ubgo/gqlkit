package commands

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Vars are the variables of a request.
type Vars map[string]any

// Has is whether something stands at path, null too.
func (v Vars) Has(path string) bool { return hasAt(v, path) }

// Check checks what stands at path, when anything does, and corrects the case
// of its enum values.
func (v Vars) Check(path string, check Check) error {
	x, has := v[path]
	if !has {
		return nil
	}
	x, err := check.value(x, path)
	if err != nil {
		return err
	}
	v[path] = x
	return nil
}

func (v Vars) put(path string, x any, from string) error {
	if v.Has(path) {
		return internal("%s is given twice, the second time by %s", path, cmpText(from, "the app"))
	}
	v[path] = x
	return nil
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

// Object is an input object as the command line gives it: whole as JSON, by
// the flags of its fields, or both for different fields. A field given twice
// is exit 2.
type Object struct {
	name string
	// fields is nil when the person gave null.
	fields map[string]any
	given  bool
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

// Map is the object; nil, which is null, when the person gave null.
func (o *Object) Map() map[string]any { return o.fields }

// Set puts a value the command fixes at path; exit 2 when the JSON has one
// there.
func (o *Object) Set(path string, x any) error { return o.put(path, x, "") }

// Check runs the generated check of the object's type. filled are the fields
// the app gives after it, so that a wrong command line never costs a lookup:
// they may be missing, and are exit 2 when the JSON has them.
func (o *Object) Check(check func(o map[string]any, at string) error, filled ...string) error {
	for _, path := range filled {
		if err := o.free(path); err != nil {
			return err
		}
	}
	if o.fields == nil {
		return nil // null, which the flag allowed
	}
	var stand []string
	for _, path := range append(filled, o.mayLack...) {
		if parent, _, nested := cutLast(path); !o.Has(path) && (!nested || o.Has(parent)) {
			stand = append(stand, path)
			_ = o.put(path, awaited{}, "")
		}
	}
	err := check(o.fields, o.name)
	for _, path := range stand {
		parent, name, nested := cutLast(path)
		in := o.fields
		if nested {
			in, _ = valueAt(o.fields, parent).(map[string]any)
		}
		delete(in, name)
	}
	return err
}

// awaited stands in a check for a value the app gives later.
type awaited struct{}

// MayLack says that a required field may be missing in Check without being
// refused when given: it has a flag, and the app gives it when nobody does.
func (o *Object) MayLack(path string) { o.mayLack = append(o.mayLack, path) }

func cutLast(path string) (parent, name string, nested bool) {
	at := strings.LastIndex(path, ".")
	if at < 0 {
		return "", path, false
	}
	return path[:at], path[at+1:], true
}

// valueAt is what stands at a path of plain maps, nil where nothing does.
func valueAt(v any, path string) any {
	for _, name := range strings.Split(path, ".") {
		o, _ := v.(map[string]any)
		v = o[name]
	}
	return v
}

// free refuses a value of the app's own where the person gave one.
func (o *Object) free(path string) error {
	switch {
	case o.fields == nil:
		return usage("%s is null, and %s.%s is always sent", o.by, o.name, path)
	case o.Has(path):
		return usage("%s gives %s.%s, which the command itself fills; leave it out", o.giver(path), o.name, path)
	}
	return nil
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

func (o *Object) put(path string, x any, from string) error {
	switch {
	case from == "":
		if err := o.free(path); err != nil {
			return err
		}
	case o.fields == nil:
		return usage("%s is null, and %s gives a field of it", o.by, from)
	case o.Has(path):
		return usage("%s and %s both give %s.%s; keep one", o.giver(path), from, o.name, path)
	default:
		o.given = true
		o.from[path] = from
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
			return usage("%s gives no object at %s.%s, and %s gives a field of it", o.giver(at), o.name, at, cmpText(from, "the command"))
		}
		in = inner
	}
	in[names[len(names)-1]] = x
	return nil
}

// Text joins the parts of a question; a value stands as a person typed it.
func Text(parts ...any) string {
	var b strings.Builder
	for _, p := range parts {
		if s, ok := p.(fmt.Stringer); ok {
			p = s.String()
		}
		b.WriteString(output.Text(p))
	}
	return b.String()
}
