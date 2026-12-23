package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"text/template"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Renderer is a format written in Go (a "go" kind format).
type Renderer func(w io.Writer, data any) error

// ErrUsage marks an error the person caused (a value a format cannot hold).
var ErrUsage = errors.New("usage")

// Options says how to write one answer.
type Options struct {
	// Format is the resolved format definition (kind and its settings).
	Format commandspec.Format
	// Pretty indents JSON.
	Pretty bool
	// Columns and From are the command's table settings, used when the
	// format has none of its own.
	Columns []commandspec.Column
	From    string
	// Selection is the GraphQL selection the answer was asked with (the
	// command's, or --select's): columns the runner makes from the rows
	// follow its order, not the order of the answer's keys.
	Selection string
	// MaxColumns caps generated columns.
	MaxColumns int
	NoHeaders  bool
	// TimeMode renders times in tables: relative, local or rfc3339.
	TimeMode string
	Now      func() time.Time
	// Renderers are the registered go formats.
	Renderers map[string]Renderer
}

// Write writes data (an ordered value or a plain one) in the format.
func Write(w io.Writer, data any, o Options) error {
	switch o.Format.Kind {
	case commandspec.FormatJSON, "":
		return writeJSON(w, data, o.Pretty)
	case commandspec.FormatYAML:
		b, err := yaml.MarshalWithOptions(yamlValue(data), yaml.UseLiteralStyleIfMultiline(true))
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	case commandspec.FormatTable:
		return writeTable(w, data, o)
	case commandspec.FormatKeyValue:
		return writeKeyValue(w, data, o.Format)
	case commandspec.FormatLines:
		return writeLines(w, data, o.Format.Path)
	case commandspec.FormatTemplate:
		t, err := template.New("output").Parse(o.Format.Text)
		if err != nil {
			return fmt.Errorf("template format: %w", err)
		}
		return t.Execute(w, templateValue(Plain(data)))
	case commandspec.FormatGo:
		r, ok := o.Renderers[o.Format.Name]
		if !ok {
			return fmt.Errorf("output format %q is not registered (app.Format)", o.Format.Name)
		}
		return r(w, data)
	}
	return fmt.Errorf("unknown output format kind %q", o.Format.Kind)
}

// templateValue makes whole numbers ints, in place: text/template prints
// the float64 123456789 as 1.23456789e+08.
func templateValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			t[k] = templateValue(x)
		}
	case []any:
		for i, x := range t {
			t[i] = templateValue(x)
		}
	case float64:
		// jqx.Number gives larger whole numbers as ints already.
		if t == math.Trunc(t) && math.Abs(t) <= jqx.MaxExact {
			return int(t)
		}
	}
	return v
}

// yamlValue turns ordered objects into map slices and JSON numbers into Go
// numbers, so YAML keeps the key order and prints numbers unquoted.
func yamlValue(v any) any {
	switch t := v.(type) {
	case *Object:
		ms := make(yaml.MapSlice, 0, len(t.Keys))
		for _, k := range t.Keys {
			ms = append(ms, yaml.MapItem{Key: k, Value: yamlValue(t.Values[k])})
		}
		return ms
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = yamlValue(x)
		}
		return out
	case json.Number:
		if i, err := strconv.ParseInt(t.String(), 10, 64); err == nil {
			return i
		}
		if u, err := strconv.ParseUint(t.String(), 10, 64); err == nil {
			return u
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
	}
	return v
}

// WriteJSONLine writes one compact JSON value and a newline.
func WriteJSONLine(w io.Writer, v any) error { return writeJSON(w, v, false) }

func writeJSON(w io.Writer, v any, pretty bool) error {
	b, err := marshal(v)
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
	_, err = w.Write(append(b, '\n'))
	return err
}

func writeLines(w io.Writer, data any, path string) error {
	rows, err := Items(data, "")
	if err != nil {
		return err
	}
	for _, r := range rows {
		res, err := jqx.Run(path, Plain(r), nil)
		if err != nil {
			return err
		}
		for _, x := range res {
			if x == nil {
				continue
			}
			line, ok := x.(string)
			if !ok {
				b, err := marshal(x)
				if err != nil {
					return err
				}
				line = string(b)
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
	}
	return nil
}
