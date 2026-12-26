package commands

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/pflag"
)

// Enum is the enum value a flag was given, upper or lower case, as the
// schema writes it. A space beside it is none of the value.
func Enum(flag, value string, values ...string) (string, error) {
	value = strings.TrimSpace(value)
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
		return nil, Usage("--%s and --%s both read stdin, and it holds one value: give one of them another way (secrets can be typed on a terminal, one after the other)", a.stdinFor, flag)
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
		} else if text, err = os.ReadFile(file); err != nil { // what follows the @ may be the JSON itself
			err = Usage("--%s: the file it names cannot be read: %v", flag, errors.Unwrap(err))
		}
		if err != nil {
			return nil, err
		}
	}
	text = bytes.TrimPrefix(text, []byte("\ufeff"))
	if len(bytes.TrimSpace(text)) == 0 {
		return nil, Usage("--%s is empty: it takes JSON", flag)
	}
	if !utf8.Valid(text) {
		return nil, Usage("--%s is not UTF-8 text", flag)
	}
	var wrong *json.SyntaxError
	if errors.As(json.Unmarshal(text, new(any)), &wrong) {
		place := int(wrong.Offset) // the text up to the fault, or all of it when the end is missing
		if !strings.Contains(wrong.Error(), "unexpected end") {
			_, size := utf8.DecodeLastRune(text[:place])
			place -= size
		}
		before := string(text[:place])
		at := utf8.RuneCountInString(before[strings.LastIndex(before, "\n")+1:])
		if place < int(wrong.Offset) || at == 0 {
			at++
		}
		if line := strings.Count(before, "\n"); line > 0 {
			return nil, Usage("--%s is not valid JSON: look at line %d, character %d", flag, line+1, at)
		}
		return nil, Usage("--%s is not valid JSON: look at character %d of %d", flag, at, utf8.RuneCount(text))
	}
	return text, nil
}

// checkVariables refuses what JSON cannot carry: text that is not UTF-8, which
// Go would send with other characters in its place, and values of no JSON type.
func checkVariables(variables map[string]any) error {
	for name, v := range variables {
		if !utf8.ValidString(fmt.Sprintf("%s", v)) { // %s writes text and JSON as they are, at any depth
			return Usage("%s is not UTF-8 text: nothing was sent", name)
		}
	}
	if _, err := JSON(variables); err != nil {
		return Exit(0, CodeError, "the variables cannot be written as JSON: "+err.Error())
	}
	return nil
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
	v := &values[T]{}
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
	to, err := parseList[T](s)
	v.to = append(v.to, to...)
	return err
}

func parseList[T any](s string) (to []T, err error) {
	if s == "" {
		return nil, Usage(`an empty value: leave the flag out (in a list of texts, an empty one is written "" with the quotes)`)
	}
	if strings.Contains(s+"\n", "\r\n") { // the csv reader would change it
		return nil, Usage("a line of it ends in a carriage return, as Windows writes it: take that out")
	}
	lines, err := csv.NewReader(strings.NewReader(s)).ReadAll()
	if err != nil && !errors.Is(err, csv.ErrFieldCount) { // lines of different lengths
		return nil, Usage("a quote is out of place: write a,b or \"a,b\",c")
	}
	if len(lines) != 1 || err != nil {
		return nil, Usage("the values are on several lines: write them on one, with commas between them")
	}
	for _, text := range lines[0] {
		one, err := parse[T](text)
		if err != nil {
			return nil, err
		}
		to = append(to, one)
	}
	return to, nil
}

func parse[T any](s string) (v T, err error) {
	if text, ok := any(&v).(*string); ok {
		if *text = s; !utf8.ValidString(s) {
			err = Usage("it is not UTF-8 text")
		}
		return v, err
	}
	err = json.Unmarshal([]byte(s), &v)
	digits, _, _ := strings.Cut(strings.ToLower(s), "e")
	var tooLarge *json.UnmarshalTypeError
	switch kind := reflect.TypeFor[T]().Kind(); {
	case kind == reflect.Bool && (err != nil || s == "null"):
		return v, Usage("write true or false")
	case kind == reflect.Float32 || kind == reflect.Float64:
		if errors.As(err, &tooLarge) && strings.HasPrefix(tooLarge.Value, "number") {
			return v, Usage("the number is too large")
		}
		if err == nil && reflect.ValueOf(v).IsZero() && strings.ContainsAny(digits, "123456789") {
			return v, Usage("the number is too small, it would be sent as 0")
		}
		if err != nil || s == "null" {
			return v, Usage("write a number as 12, -0.5 or 1e3")
		}
		if f := reflect.ValueOf(v); !f.IsZero() {
			typed, _ := new(big.Rat).SetString(strings.TrimSpace(s)) // JSON allows the space
			sent, _ := new(big.Rat).SetString(strconv.FormatFloat(f.Float(), 'g', -1, f.Type().Bits()))
			if typed.Cmp(sent) != 0 {
				return v, Usage("the number has more digits than can be sent")
			}
		}
	case err != nil || s == "null":
		bits := reflect.TypeFor[T]().Bits()
		if strings.HasPrefix(kind.String(), "uint") {
			return v, Usage("write a whole number as 12, from 0 to %d", ^uint64(0)>>(64-bits))
		}
		most := int64(1)<<(bits-1) - 1
		return v, Usage("write a whole number as 12 or -3, from %d to %d", -most-1, most)
	}
	return v, nil
}
