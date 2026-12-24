package commands

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Checks of input objects and other JSON, before anything is sent. The
// generated code has one function per input object type; they correct the case
// of enum values in place. A message names the place and never the value.

// Check is what a value of one type must be.
type Check struct {
	required bool
	notNull  bool
	check    func(v any, at string) (any, error)
}

func (c Check) value(v any, at string) (any, error) {
	switch v.(type) {
	case awaited:
		return v, nil
	case nil:
		if c.notNull {
			return nil, usage("%s is null, and must not be", at)
		}
		return nil, nil
	}
	return c.check(v, at)
}

// Fields are the fields of an input object type.
type Fields map[string]Check

// CheckFields checks o: every field is known, of its type, and there when it
// is required. A message says where o stands: "input.style".
func CheckFields(o *Object, fields Fields) error {
	names := slices.Sorted(maps.Keys(fields))
	for _, name := range slices.Sorted(maps.Keys(o.fields)) {
		c, known := fields[name]
		if !known {
			return usage("%s has no field %s; it has %s", o.name, name, strings.Join(names, ", "))
		}
		v, err := c.value(o.fields[name], o.name+"."+name)
		if err != nil {
			return err
		}
		o.fields[name] = v
	}
	for _, name := range names {
		if _, has := o.fields[name]; !has && fields[name].required {
			return usage("%s.%s is missing", o.name, name)
		}
	}
	return nil
}

// must is a check that leaves the value as it is.
func must(kind string, fits func(v any) bool) Check {
	return Check{check: func(v any, at string) (any, error) {
		if !fits(v) {
			return nil, usage("%s must be %s", at, kind)
		}
		return v, nil
	}}
}

func isText(v any) bool { _, ok := v.(string); return ok }

// isNumber is whether v is a number that read takes.
func isNumber[T any](read func(text string) (T, error)) func(v any) bool {
	return func(v any) bool {
		switch v.(type) {
		case string, bool, []any, map[string]any:
			return false
		}
		_, err := read(output.Text(v))
		return err == nil
	}
}

// The checks of the built-in types and of custom scalars by their kind.
var (
	CheckString = must("a text", isText)
	// CheckID takes a text that is not blank, or a whole number.
	CheckID = must("an id: a text that is not blank, or a whole number", func(v any) bool {
		s, ok := v.(string)
		return ok && strings.TrimSpace(s) != "" || isNumber(readWhole)(v)
	})
	CheckInt   = must("a whole number of 32 bits", isNumber(readInt))
	CheckWhole = must("a whole number", isNumber(readWhole))
	CheckFloat = must("a number", isNumber(readFloat))
	CheckBool  = must("true or false", func(v any) bool { _, ok := v.(bool); return ok })
	// CheckTime takes RFC 3339 or a day; ages are for flags.
	CheckTime = checkTime(time.RFC3339, "a time like 2026-01-31T12:00:00Z")
	CheckDate = checkTime(time.DateOnly, "a day like 2026-01-31")
	// CheckAny takes any JSON: a custom scalar nobody gave a kind.
	CheckAny = must("JSON", func(any) bool { return true })
)

func checkTime(layout, kind string) Check {
	return Check{check: func(v any, at string) (any, error) {
		s, _ := v.(string)
		out, ok := absoluteTime(s, layout)
		if !ok {
			return nil, usage("%s must be %s", at, kind)
		}
		return out, nil
	}}
}

// CheckEnum takes one of values, in any case.
func CheckEnum(values ...string) Check {
	return Check{check: func(v any, at string) (any, error) {
		s, _ := v.(string)
		out, err := readEnum(s, values)
		if err != nil {
			return nil, usage("%s %v", at, err)
		}
		return out, nil
	}}
}

// Without refuses texts that differ from a choice in case alone, and are values
// of the enum that a hook left out.
func (c Check) Without(values ...string) Check {
	check := c.check
	c.check = func(v any, at string) (any, error) {
		if s, ok := v.(string); ok && slices.Contains(values, s) {
			return nil, usage("%s is a value this command does not take", at)
		}
		return check(v, at)
	}
	return c
}

// CheckList takes a list whose items pass item, or one item alone, which is a
// list of one.
func CheckList(item Check) Check {
	return Check{check: func(v any, at string) (any, error) {
		list, ok := v.([]any)
		if !ok {
			list = []any{v}
		}
		for i, x := range list {
			x, err := item.value(x, fmt.Sprintf("%s[%d]", at, i))
			if err != nil {
				return nil, err
			}
			list[i] = x
		}
		return list, nil
	}}
}

// CheckObject takes an object that passes check, a generated function.
func CheckObject(check func(o *Object) error) Check {
	return Check{check: func(v any, at string) (any, error) {
		fields, ok := v.(map[string]any)
		if !ok {
			return nil, usage("%s must be an object", at)
		}
		return v, check(&Object{name: at, fields: fields})
	}}
}

// NotNull refuses null; the value may be left out.
func NotNull(c Check) Check { c.notNull = true; return c }

// Required refuses null and a value left out.
func Required(c Check) Check { c.required, c.notNull = true, true; return c }
