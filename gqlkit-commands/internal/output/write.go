package output

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Format is one format a command prints in. Kind is one of commandspec's
// format kinds; the other fields are that kind's.
type Format struct {
	Name, Kind string
	Columns    []Column
	// Template is a template's text.
	Template string
	// Style, Key and Value are a key-value format's: Key and Value are paths of
	// fields in a row.
	Style, Key, Value string
	Render            func(w io.Writer, rows []any) error
}

// Options says how one value is written.
type Options struct {
	Context context.Context
	// Rows is jq from the value to its rows, for every format but JSON and YAML.
	// "" is the value itself.
	Rows string
	// PlainColumns makes a table's columns from its rows' plain fields: --select
	// or --jq gave them other fields than the columns read.
	PlainColumns bool
	// Pretty indents JSON.
	Pretty    bool
	NoHeaders bool
	// Terminal drops the characters that would act on a terminal.
	Terminal bool
	// Next says that another value was written before this one.
	Next bool
	// Mask is the text of a masked value. A path that needs an object where it
	// stands gives the mask.
	Mask string
	Now  time.Time
	// Holes says that the server could not give everything: a null row has no
	// pair, and the error beside the data says why.
	Holes bool
	// Note is told what a format could not say.
	Note func(string)
}

// ErrNoColumns is a table of rows with nothing but objects and lists in them.
var ErrNoColumns = errors.New("the rows have no plain fields to show in a table; use -o json")

// Write writes v, a decoded value, in the format.
func (f Format) Write(w io.Writer, v any, o Options) error {
	switch f.Kind {
	case commandspec.FormatJSON:
		return writeJSON(w, v, o.Pretty)
	case commandspec.FormatYAML:
		return writeYAML(w, v, o.Next)
	}
	v, err := under(v, o)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	switch f.Kind {
	case commandspec.FormatTable:
		err = writeTable(&out, v, f.Columns, o)
	case commandspec.FormatKeyValue:
		err = writeKeyValue(&out, v, f, o)
	case commandspec.FormatTemplate:
		err = writeTemplate(&out, v, f, o)
	case commandspec.FormatGo:
		if err = f.Render(&out, rowsOf(v)); err != nil {
			err = fmt.Errorf("the format %s: %w", f.Name, err)
		}
	default:
		err = fmt.Errorf("unknown kind of format %q", f.Kind)
	}
	if err != nil {
		return err // nothing is written of what did not fit whole
	}
	text := out.String()
	if o.Terminal {
		text = Clean(text)
	}
	_, err = io.WriteString(w, text)
	return err
}

// plainPath is a path that needs no jq: walked by hand it keeps the order of the
// keys.
var plainPath = regexp.MustCompile(`^\.[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// under is the part of v that holds the rows.
func under(v any, o Options) (any, error) {
	switch {
	case o.Rows == "", o.Rows == ".", v == nil:
		return v, nil
	case plainPath.MatchString(o.Rows):
		return orEmpty(At(v, o.Rows[1:])), nil
	}
	res, err := jqx.Run(o.Context, o.Rows, Plain(v))
	if err != nil {
		return nil, fmt.Errorf("the rows cannot be read: %w", err)
	}
	if len(res) == 1 {
		return orEmpty(res[0]), nil
	}
	return res, nil
}

// orEmpty is a null list of rows as an empty one.
func orEmpty(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}

// rowsOf is a list's items, or one value as the only row; null is no row.
func rowsOf(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	}
	return []any{v}
}

// pathIn is what a jq path finds in a row; the mask where a masked value stands
// in its way.
func pathIn(row any, path string, o Options) ([]any, error) {
	res, err := jqx.Run(o.Context, path, Plain(row))
	if err != nil && o.Mask != "" && holds(row, o.Mask) {
		return []any{o.Mask}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s does not fit a row: %w", path, err)
	}
	return res, nil
}

func holds(v any, text string) bool {
	switch t := v.(type) {
	case string:
		return t == text
	case []any:
		return slices.ContainsFunc(t, func(x any) bool { return holds(x, text) })
	case *Object:
		return holds(t.Values, text)
	case map[string]any:
		for _, x := range t {
			if holds(x, text) {
				return true
			}
		}
	}
	return false
}

func writeJSON(w io.Writer, v any, pretty bool) error {
	b, err := Marshal(v)
	if err != nil {
		return err
	}
	if pretty {
		var buf bytes.Buffer
		if err := json.Indent(&buf, b, "", "  "); err != nil {
			return err
		}
		b = buf.Bytes()
	}
	_, err = io.WriteString(w, EscapeControls(string(b))+"\n")
	return err
}

func writeTemplate(w io.Writer, v any, f Format, o Options) error {
	// missingkey: a field that --jq dropped is no "<no value>".
	t, err := template.New(f.Name).Option("missingkey=error").Funcs(templateFuncs).Parse(f.Template)
	if err != nil {
		return err
	}
	nulls := 0
	if err := t.Execute(w, forTemplate(Plain(v), &nulls)); err != nil {
		return fmt.Errorf("the format %s does not fit the answer: %w", f.Name, templateReason(err))
	}
	o.noteNulls(nulls)
	return nil
}

// CheckTemplate is whether a template parses.
func CheckTemplate(name, text string) error {
	_, err := template.New(name).Funcs(templateFuncs).Parse(text)
	return err
}

// templateReason is a template's error without the value it quotes at its end,
// which may be cut in the middle of a secret.
func templateReason(err error) error {
	text := err.Error()
	for _, before := range []string{"range can't iterate over ", "error calling "} {
		if at := strings.Index(text, before); at >= 0 {
			return errors.New(text[:at] + strings.TrimSpace(before))
		}
	}
	return err
}
