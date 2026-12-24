package commands

import (
	"errors"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Target takes the values of a request by path ("name" is a variable, or a
// field of the object): Vars or an Object.
type Target interface {
	Has(path string) bool
	// put puts v at path. from is the flag that gave it, "" for the app.
	put(path string, v any, from string) error
}

// ErrNotSet is what a Code function returns when it has no value. An optional
// argument is then not sent; a required one is exit 2 with the error's text,
// so wrap it: fmt.Errorf("pass --workspace: %w", commands.ErrNotSet). An empty
// text without an error means the same.
var ErrNotSet = errors.New("not set")

// placeholder stands on a dry run for a value that a lookup would find.
type placeholder string

func (p placeholder) String() string { return string(p) }

// Fill puts the app's value for a required argument at path. On a dry run a
// value that needs a lookup is the text "$lookup:<name>".
func Fill[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error)) error {
	return fill(c, to, path, f, true)
}

// FillOptional is Fill for an argument that may be left out.
func FillOptional[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error)) error {
	return fill(c, to, path, f, false)
}

func fill[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error), required bool) error {
	if o, ok := to.(*Object); ok { // before the function, which may send a lookup
		if err := o.free(path); err != nil {
			return err
		}
	}
	v, err := valueOf(c, path, f)
	switch {
	case err == nil:
		return to.put(path, v, "")
	case !errors.Is(err, ErrNotSet):
		return err
	case !required:
		return nil
	}
	return notSet(path, err)
}

func notSet(name string, err error) error {
	if err == ErrNotSet { //nolint:errorlint // a wrapped one says more
		return usage("%s is not set", name)
	}
	return usage("%v", err)
}

// valueOf is what a function of the app gives; ErrNotSet for an empty text.
func valueOf[T any](c *Ctx, name string, f func(*Ctx) (T, error)) (any, error) {
	v, err := f(c)
	if errors.Is(err, ErrDryRun) {
		if c.DryRun() {
			return placeholder("$lookup:" + name), nil
		}
		return nil, internal("%s: the app says it is a dry run, and it is not", name)
	}
	if err != nil {
		return nil, err
	}
	if s, ok := any(v).(string); ok && strings.TrimSpace(s) == "" {
		return nil, ErrNotSet
	}
	return v, nil
}

// Value is what Fill would put, for a word of a question and for a handler.
func Value[T any](c *Ctx, name string, f func(*Ctx) (T, error)) (string, error) {
	v, err := valueOf(c, name, f)
	if errors.Is(err, ErrNotSet) {
		return "", notSet(name, err)
	}
	if err != nil {
		return "", err
	}
	return Text(v), nil
}

// waits is whether a value is awaited from a lookup in what a request sends.
func waits(v any) bool {
	switch t := v.(type) {
	case placeholder:
		return true
	case Vars:
		return waits(map[string]any(t))
	case map[string]any:
		for _, x := range t {
			if waits(x) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if waits(x) {
				return true
			}
		}
	}
	return false
}

// When asks the app whether a command needs its question. The function gets
// what the server will act on: a copy of vars in which defaults filled in what
// was left out, read into its struct. On a dry run whose variables wait for a
// lookup nobody can say: the answer is yes, and the request printed says
// "confirmUnsure".
func When[A any](c *Ctx, vars Vars, defaults func(vars map[string]any), when func(A) bool) (bool, error) {
	if c.DryRun() && waits(vars) {
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		c.run.unsure = true
		return true, nil
	}
	var args A
	raw, err := output.Marshal(vars)
	if err == nil {
		var v any
		if v, err = output.Decode(raw); err == nil {
			sent, _ := output.Plain(v).(map[string]any)
			defaults(sent)
			raw, err = output.Marshal(sent)
		}
	}
	if err != nil {
		return false, internal("the variables are no JSON: %v", err)
	}
	if err := decodeInto(raw, &args); err != nil {
		return false, err
	}
	return when(args), nil
}

// Default sets o[name] when it is missing. An explicit null stays.
func Default(o map[string]any, name string, value any) {
	if _, has := o[name]; !has {
		o[name] = value
	}
}

// EachObject calls defaults for v, an object, or for every object of the list
// v, at any depth.
func EachObject(v any, defaults func(o map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		if t != nil {
			defaults(t)
		}
	case []any:
		for _, x := range t {
			EachObject(x, defaults)
		}
	}
}
