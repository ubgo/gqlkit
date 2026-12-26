package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/spf13/pflag"
)

// JSON is v as JSON, with <, > and & as they are.
func JSON(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

// ReadJSON is the JSON a flag was given, or that of the file it names with
// @file; @/dev/stdin is the App's stdin.
func (a *App) ReadJSON(flag, value string) (json.RawMessage, error) {
	text := []byte(value)
	if file, ok := strings.CutPrefix(value, "@"); ok {
		var err error
		if file == "/dev/stdin" {
			text, err = io.ReadAll(a.In())
		} else {
			text, err = os.ReadFile(file)
		}
		if err != nil {
			return nil, Usage("--%s: %v", flag, err)
		}
	}
	if !utf8.Valid(text) {
		return nil, Usage("--%s is not valid JSON: it is not UTF-8 text", flag)
	}
	if err := json.Unmarshal(text, new(json.RawMessage)); err != nil { // any would refuse 1e400
		return nil, Usage("--%s is not valid JSON: %v", flag, err)
	}
	return text, nil
}

// Value adds a flag for a text, a number, or yes and no. A number is written as
// JSON writes it: pflag would read 010 as 8, and take NaN, which no request can
// hold.
func Value[T any](flags *pflag.FlagSet, name, help string) *T {
	v := &value[T]{}
	if f := flags.VarPF(v, name, "", help); v.Type() == "bool" {
		f.NoOptDefVal = "true"
	}
	return &v.to
}

// Values adds a flag for a list, given as a,b or more than once.
func Values[T any](flags *pflag.FlagSet, name, help string) *[]T {
	v := &values[T]{to: []T{}} // --ids "" is the empty list, not null
	flags.Var(v, name, help)
	flags.Lookup(name).DefValue = "" // the help would show "(default [])"
	return &v.to
}

type value[T any] struct {
	to   T
	text string
}

func (v *value[T]) Set(s string) (err error) {
	v.to, err = parse[T](s)
	v.text = s
	return err
}
func (v *value[T]) String() string { return v.text }
func (v *value[T]) Type() string   { return kindOf[T]() }

type values[T any] struct{ to []T }

func (v *values[T]) String() string { return fmt.Sprint(v.to) }
func (v *values[T]) Type() string   { return strings.TrimRight(kindOf[T](), "0123456789") + ",..." }

// kindOf is the word in the help, as pflag has it for its own flags: every
// whole number is an int.
func kindOf[T any]() string {
	kind := reflect.TypeFor[T]().Kind()
	if reflect.Int8 <= kind && kind <= reflect.Uint64 && kind != reflect.Int64 {
		return "int"
	}
	return fmt.Sprintf("%T", *new(T))
}

func (v *values[T]) Set(s string) error {
	texts, err := split(s)
	if err != nil {
		return err
	}
	for _, text := range texts {
		one, err := parse[T](text)
		if err != nil {
			return err
		}
		v.to = append(v.to, one)
	}
	return nil
}

const quoting = `write a,b or "a,b",c, and for a value with quotes "say ""hi"""`

// split takes a list apart at its commas. A value that begins with a quote
// goes to the next one and may hold commas; "" in it is a quote. All else in a
// value, line ends too, is the value's. Nothing at all is no value.
func split(s string) (list []string, err error) {
	for more := s != ""; more; {
		var text string
		if quoted, ok := strings.CutPrefix(s, `"`); ok {
			for {
				part, rest, closed := strings.Cut(quoted, `"`)
				if !closed {
					return nil, errors.New("a quote is not closed: " + quoting)
				}
				text += part
				if quoted, ok = strings.CutPrefix(rest, `"`); !ok {
					s = rest
					break
				}
				text += `"`
			}
			if s, more = strings.CutPrefix(s, ","); !more && s != "" {
				return nil, errors.New("text follows a closed quote: " + quoting)
			}
		} else {
			text, s, more = strings.Cut(s, ",")
		}
		list = append(list, text)
	}
	return list, nil
}

// parse turns the text of a flag into the value that is sent.
func parse[T any](s string) (v T, err error) {
	if text, ok := any(&v).(*string); ok {
		if *text = s; !utf8.ValidString(s) { // JSON would carry other characters
			err = errors.New("it is not UTF-8 text, and JSON holds no other")
		}
		return v, err
	}
	if err = json.Unmarshal([]byte(s), &v); err == nil && strings.TrimSpace(s) != "null" {
		return v, nil
	}
	kind, number := reflect.TypeFor[T]().Kind(), strings.TrimSpace(s)
	whole := strings.Trim(number, "-0123456789") == ""
	switch float := kind == reflect.Float32 || kind == reflect.Float64; {
	case kind == reflect.Bool:
		return v, errors.New("write true or false")
	case number != "" && strings.Contains("-0123456789", number[:1]) && json.Valid([]byte(number)) && (whole || float):
		return v, fmt.Errorf("the number does not fit (it is sent as %T)", v)
	case float:
		return v, fmt.Errorf("write a number as 12, -0.5 or 1e3 (it is sent as a %T)", v)
	}
	return v, fmt.Errorf("write a whole number as 12 (it is sent as an %T)", v)
}
