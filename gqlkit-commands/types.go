package commands

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// ID is a GraphQL ID.
type ID string

// UnmarshalJSON takes a number too: some servers send one for an ID.
func (id *ID) UnmarshalJSON(b []byte) error {
	var text string
	if json.Unmarshal(b, &text) == nil {
		*id = ID(text)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return errors.New("an id is a text or a number")
	}
	*id = ID(n.String())
	return nil
}

// Time is a point in time as the server writes it, RFC 3339. A flag's value is
// checked when it is read; an answer's is kept as it came.
type Time string

// Time is the point in time.
func (t Time) Time() (time.Time, error) { return time.Parse(time.RFC3339Nano, string(t)) }

// Date is a day, YYYY-MM-DD.
type Date string

// Time is the start of the day, in UTC.
func (d Date) Time() (time.Time, error) { return time.Parse(time.DateOnly, string(d)) }

// Opt is a nullable field of an input object: left out, null or a value. Its
// zero value is left out. A pointer could not tell null, which clears a field,
// from a field left out.
type Opt[T any] struct {
	set   bool
	value *T // nil is null; a pointer, so a type may hold itself
}

// Some is a value.
func Some[T any](v T) Opt[T] { return Opt[T]{set: true, value: &v} }

// Null is an explicit null.
func Null[T any]() Opt[T] { return Opt[T]{set: true} }

// OptOf is the value p points to; left out for nil.
func OptOf[T any](p *T) Opt[T] {
	if p == nil {
		return Opt[T]{}
	}
	return Some(*p)
}

// Get is the value; ok is false for null and for a field left out.
func (o Opt[T]) Get() (v T, ok bool) {
	if o.value == nil {
		return v, false
	}
	return *o.value, true
}

// IsZero is whether the field is left out, which the tag omitzero asks.
func (o Opt[T]) IsZero() bool { return !o.set }

// IsNull is whether the field is an explicit null.
func (o Opt[T]) IsNull() bool { return o.set && o.value == nil }

// MarshalJSON writes the value, or null.
func (o Opt[T]) MarshalJSON() ([]byte, error) { return output.Marshal(o.value) }

// UnmarshalJSON reads a value or null: the field is there.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.set, o.value = true, nil
	return json.Unmarshal(b, &o.value)
}

// Ptr is a pointer to v, for an optional variable.
func Ptr[T any](v T) *T { return &v }

// DefaultIn is o with the schema's defaults filled in inside its value.
func DefaultIn[T any](o Opt[T], fill func(T) T) Opt[T] {
	if v, ok := o.Get(); ok {
		return Some(fill(v))
	}
	return o
}

// DefaultEach is a copy of a list with the schema's defaults filled in inside
// each item.
func DefaultEach[T any](list []T, fill func(T) T) []T {
	out := slices.Clone(list)
	for i, v := range out {
		out[i] = fill(v)
	}
	return out
}

// Word is an argument as a question shows it: null and an empty text as JSON
// writes them, so that neither looks like nothing. none stands for an argument
// that is left out. On a dry run a value that waits for a lookup is
// "$lookup:<path>". A line break shows as \n: the rest would pass for a line
// of the question.
func Word[T any](c *Ctx, path string, v T, none ...string) string {
	c.run.planning.Lock()
	awaited := slices.Contains(c.run.awaited, path)
	c.run.planning.Unlock()
	if awaited {
		return lookupMark + path
	}
	if len(none) > 0 && reflect.ValueOf(v).IsZero() {
		return none[0]
	}
	b, err := json.Marshal(v) // a Secret stays hidden
	if err != nil {
		return ""
	}
	x, err := output.Decode(b)
	if err != nil {
		return ""
	}
	if text := strings.TrimSpace(output.Text(x)); text != "" {
		return strings.ReplaceAll(text, "\n", `\n`)
	}
	return string(b)
}
