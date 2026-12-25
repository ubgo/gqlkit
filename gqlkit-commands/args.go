package commands

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/pflag"
)

// Enum is the enum value a flag was given, upper or lower case, as the
// schema writes it.
func Enum(flag, value string, values ...string) (string, error) {
	if slices.Contains(values, value) {
		return value, nil
	}
	var fits []string
	for _, v := range values {
		if strings.EqualFold(v, value) {
			fits = append(fits, v)
		}
	}
	if len(fits) == 1 {
		return fits[0], nil
	}
	return "", Usage("--%s takes %s", flag, strings.Join(values, ", "))
}

// Enums is Enum for a flag that takes a list.
func Enums(flag string, given []string, values ...string) ([]string, error) {
	out := make([]string, len(given))
	for i, g := range given {
		v, err := Enum(flag, g, values...)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// ReadStdin is all of stdin, for one flag (its name) a run: a second one
// would find nothing left, so it is wrong use.
func (a *App) ReadStdin(flag string) ([]byte, error) {
	if a.stdinFor != "" {
		return nil, Usage("--%s and --%s both read stdin: give one of them another way", a.stdinFor, flag)
	}
	a.stdinFor = flag
	return io.ReadAll(a.In())
}

// JSON is v as JSON, with <, > and & as they are.
func JSON(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

// ReadJSON is the JSON a flag was given, or that of the file it names with
// @file; @/dev/stdin is the App's stdin. The error never repeats the text: it
// may hold a secret.
func (a *App) ReadJSON(flag, value string) (json.RawMessage, error) {
	text := []byte(value)
	if file, ok := strings.CutPrefix(value, "@"); ok {
		var err error
		if file == "/dev/stdin" {
			text, err = a.ReadStdin(flag)
		} else if text, err = os.ReadFile(file); err != nil {
			err = Usage("--%s: %v", flag, err)
		}
		if err != nil {
			return nil, err
		}
	}
	if !json.Valid(text) {
		return nil, Usage("--%s is not valid JSON", flag)
	}
	return text, nil
}

// checkText refuses text that is not UTF-8: JSON cannot carry it, and Go would
// send other characters in its place.
func checkText(variables map[string]any) error {
	for name, v := range variables {
		if !utf8.ValidString(fmt.Sprintf("%s", v)) { // %s writes text and JSON as they are, at any depth
			return Usage("%s is not UTF-8 text: nothing was sent", name)
		}
	}
	return nil
}

// Value adds a flag for a number. It takes a number as JSON writes it: pflag
// would read 010 as 8, and take NaN, which no request can hold.
func Value[T any](flags *pflag.FlagSet, name, help string) *T {
	v := &value[T]{}
	flags.Var(v, name, help)
	return &v.to
}

// Values adds a flag for a list, given as a,b or more than once.
func Values[T any](flags *pflag.FlagSet, name, help string) *[]T {
	v := &values[T]{}
	flags.Var(v, name, help)
	flags.Lookup(name).DefValue = "" // the help would show "(default [])"
	return &v.to
}

type value[T any] struct {
	to   T
	text string
}

func (v *value[T]) Set(s string) (err error) { v.text = s; v.to, err = parse[T](s); return err }
func (v *value[T]) String() string           { return v.text }
func (v *value[T]) Type() string             { return fmt.Sprintf("%T", v.to) }

type values[T any] struct {
	to    []T
	texts []string
}

func (v *values[T]) String() string { return "[" + strings.Join(v.texts, ",") + "]" }
func (v *values[T]) Type() string   { var one T; return fmt.Sprintf("%TSlice", one) }

func (v *values[T]) Set(s string) error {
	if v.to == nil {
		v.to = []T{}
	}
	if s == "" {
		return nil
	}
	if strings.Contains(s+"\n", "\r\n") { // the csv reader would change it
		return errors.New("a value ends in a carriage return: take it out")
	}
	lines, err := csv.NewReader(strings.NewReader(s)).ReadAll()
	if err != nil {
		return err
	}
	if len(lines) != 1 {
		return errors.New("the values are on several lines: put commas between them")
	}
	for _, text := range lines[0] {
		one, err := parse[T](text)
		if err != nil {
			return err
		}
		v.to, v.texts = append(v.to, one), append(v.texts, text)
	}
	return nil
}

func parse[T any](s string) (v T, err error) {
	if text, ok := any(&v).(*string); ok {
		*text = s
		return v, nil
	}
	err = json.Unmarshal([]byte(s), &v)
	digits, _, _ := strings.Cut(strings.ToLower(s), "e")
	var tooLarge *json.UnmarshalTypeError
	switch kind := reflect.TypeFor[T]().Kind(); {
	case kind == reflect.Bool && (err != nil || s == "null"):
		return v, errors.New("write true or false")
	case kind == reflect.Float32 || kind == reflect.Float64:
		if errors.As(err, &tooLarge) && strings.HasPrefix(tooLarge.Value, "number") {
			return v, errors.New("the number is too large")
		}
		if err == nil && reflect.ValueOf(v).IsZero() && strings.ContainsAny(digits, "123456789") {
			return v, errors.New("the number is too small, it would be sent as 0")
		}
		if err != nil || s == "null" {
			return v, errors.New("write a number as 12, -0.5 or 1e3")
		}
	case err != nil || s == "null":
		return v, fmt.Errorf("write a whole number that %T can hold, as 12 or -3", v)
	}
	return v, nil
}
