package commands

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// JSONInput is a flag that takes JSON: in the command line, from a file
// ("@path") or from stdin ("-"). Numbers keep every digit.
type JSONInput struct {
	entry   *entry
	secrets []string
	notNull bool
}

// JSONFlag is a flag for one JSON value.
func JSONFlag(cmd *cobra.Command, name, doc string) *JSONInput {
	e := newEntry(cmd, name, doc, "json")
	e.stdin = func(text string) bool { return text == "-" }
	return &JSONInput{entry: e}
}

// JSONListFlag is a flag for a list of JSON values: given once per item, or
// with a JSON list whose items are added.
func JSONListFlag(cmd *cobra.Command, name, doc string) *JSONInput {
	f := JSONFlag(cmd, name, doc)
	f.entry.list = true
	return f
}

// Secrets says which fields of the JSON are secret, by path ("auth.token",
// through lists). The JSON is then taken from a file or stdin only, and their
// values are secrets of the run.
func (f *JSONInput) Secrets(paths ...string) *JSONInput { f.secrets = paths; return f }

// NotNull says that Raw refuses null: the API does.
func (f *JSONInput) NotNull() *JSONInput { f.notNull = true; return f }

// Given is whether the person typed the flag. It does not read it.
func (f *JSONInput) Given() bool { return f.entry.typed }

// Object reads the flag as a whole input object, empty when it was not typed.
// path is the object's in the request.
func (f *JSONInput) Object(path string) (*Object, error) {
	o := NewObject(path)
	v, given, err := f.value()
	if err != nil || !given {
		return o, err
	}
	fields, ok := v.(map[string]any)
	if !ok {
		return nil, usage("%s must be a JSON object", f.entry.label())
	}
	o.fields, o.given, o.by = fields, true, f.entry.label()
	return o, nil
}

// List reads the flag as a whole list: the items of a JSONListFlag, or the JSON
// list of a JSONFlag.
func (f *JSONInput) List(path string) (*Object, error) {
	v, given, err := f.value()
	if err != nil {
		return nil, err
	}
	list, ok := v.([]any)
	if given && !ok {
		return nil, usage("%s must be a JSON list", f.entry.label())
	}
	return &Object{name: path, list: list, given: given, by: f.entry.label()}, nil
}

// Raw is the JSON as it is, for an argument of a scalar nobody gave a kind;
// nil when the flag was not typed.
func (f *JSONInput) Raw() (json.RawMessage, error) {
	v, given, err := f.value()
	if err != nil || !given {
		return nil, err
	}
	if v == nil && f.notNull {
		return nil, usage("%s is null, and must not be", f.entry.label())
	}
	raw, err := output.Marshal(v)
	if err != nil {
		return nil, internal("%s: %v", f.entry.label(), err)
	}
	return raw, nil
}

// Into puts the JSON at path of o when the flag was typed.
func (f *JSONInput) Into(o *Object, path string) error {
	v, given, err := f.value()
	if err != nil || !given {
		return err
	}
	return o.put(path, v, f.entry.label())
}

// value is the JSON typed; of a list flag all of its items.
func (f *JSONInput) value() (v any, given bool, err error) {
	e := f.entry
	e.read = true
	if !e.typed {
		return nil, false, nil
	}
	if !e.list {
		v, err = f.read(e.texts[0])
		return v, true, err
	}
	all := []any{}
	for _, text := range e.texts {
		if v, err = f.read(text); err != nil {
			return nil, true, err
		}
		if items, ok := v.([]any); ok {
			all = append(all, items...)
			continue
		}
		all = append(all, v)
	}
	return all, true, nil
}

func (f *JSONInput) read(text string) (any, error) {
	e, r := f.entry, f.entry.run()
	path, isFile := strings.CutPrefix(text, "@")
	var err error
	switch {
	case text == "-":
		if _, err = r.await(r.jsonStart); err == nil {
			text, err = r.readFile("-")
		}
	case isFile:
		text, err = r.readFile(path)
	case len(f.secrets) > 0:
		// Others see the command line, and the shell keeps it.
		return nil, usage("%s can hold a secret (%s): give it as @file or - for stdin", e.label(), strings.Join(f.secrets, ", "))
	}
	if err != nil {
		return nil, r.inputError(e.label(), err)
	}
	v, err := readJSON(text)
	if err != nil {
		return nil, usage("%s %v", e.label(), err)
	}
	for _, path := range f.secrets {
		r.secrets.add(textsOf(v, path[strings.LastIndex(path, ".")+1:])...)
	}
	return v, nil
}

const byteOrderMark = "\ufeff"

// jsonStart refuses a stdin that starts no JSON at its first character: a wrong
// program may never end. Blanks and a byte order mark before it are dropped.
func (r *run) jsonStart() (string, error) {
	for n := range maxInput {
		c, size, err := r.in.ReadRune()
		switch {
		case err != nil:
			return "", nil // its reader says so
		case n == 0 && string(c) == byteOrderMark, strings.ContainsRune(" \t\r\n", c):
		case strings.ContainsRune(`{["-0123456789tfn`, c):
			return "", r.in.UnreadRune()
		case c == utf8.RuneError && size == 1:
			return "", errNotUTF8
		default:
			_, err = readJSON(" " + string(c)) // a second mark too
			return "", err
		}
	}
	return "", nil // blanks alone, which are too long for its reader
}

// readJSON is one JSON value with plain maps and every digit of its numbers.
func readJSON(text string) (any, error) {
	v, err := output.DecodeOnce([]byte(strings.TrimPrefix(text, byteOrderMark)))
	if err != nil {
		return nil, errors.New("is not JSON: " + err.Error())
	}
	// encoding/json gives U+FFFD for half of a character that JSON escapes
	// ("\ud83d"), so another text would be sent without a word.
	low := strings.ToLower(text)
	if holdsText(v, "\ufffd") && !strings.Contains(low, "\ufffd") && !strings.Contains(low, `\ufffd`) {
		return nil, errors.New(`escapes half of a character (\ud83d without its other half); write the whole one`)
	}
	return output.Plain(v), nil
}

func holdsText(v any, part string) bool {
	found := false
	eachText(v, func(text string) { found = found || strings.Contains(text, part) })
	return found
}

// eachText calls do for every key, text and number in a decoded value.
func eachText(v any, do func(text string)) {
	switch t := v.(type) {
	case nil, bool:
	case []any:
		for _, x := range t {
			eachText(x, do)
		}
	case *output.Object:
		eachText(t.Values, do)
	case map[string]any:
		for k, x := range t {
			do(k)
			eachText(x, do)
		}
	default:
		do(output.Text(v))
	}
}

// textsOf are the texts and numbers of the fields of a name, at every depth, and
// of the whole value for "".
func textsOf(v any, name string) (texts []string) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			texts = append(texts, textsOf(x, name)...)
		}
	case map[string]any:
		for k, x := range t { // the names of its fields are no secret
			if k == name {
				texts = append(texts, textsOf(x, "")...)
			} else {
				texts = append(texts, textsOf(x, name)...)
			}
		}
	case nil, bool:
	default:
		if name == "" {
			texts = append(texts, output.Text(v))
		}
	}
	return texts
}
