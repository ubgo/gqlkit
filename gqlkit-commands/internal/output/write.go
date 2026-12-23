package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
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

// Reason is a failure said in this package's words. Text names what the
// settings name (a format, a style, a field, a path) and never a value of
// the data: the runner's error line shows it as it is, and only what Err
// says is cleaned of the run's values.
type Reason struct {
	Text string
	// Err is what failed underneath, said after Text.
	Err error
	// Kind is the package's mark for errors.Is (ErrUsage, ErrColumn), if any.
	Kind error
}

func (r *Reason) Error() string {
	if r.Err == nil {
		return r.Text
	}
	return r.Text + ": " + r.Err.Error()
}

func (r *Reason) Unwrap() error { return r.Err }

// Is reports whether target is the reason's mark.
func (r *Reason) Is(target error) bool { return r.Kind != nil && target == r.Kind }

// reason is a Reason with a formatted text.
func reason(format string, args ...any) error { return &Reason{Text: fmt.Sprintf(format, args...)} }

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
	// Records: the value's objects are records a request document
	// selected field by field, so one object of objects is one row (with
	// no plain field), never a row per key; that layout is for values no
	// document fixed (a handler's value, a --jq result, a JSON scalar).
	Records bool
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
			return &Reason{Text: "template format", Err: err}
		}
		return templateError(t.Execute(w, templateValue(Exact(data))))
	case commandspec.FormatGo:
		r, ok := o.Renderers[o.Format.Name]
		if !ok {
			return reason("output format %q is not registered (app.Format)", o.Format.Name)
		}
		if err := r(w, data); err != nil {
			// The renderer's own text may quote the answer.
			return reason("the %s format could not write the answer (its error is not shown: it may hold a value)", o.Format.Name)
		}
		return nil
	}
	return reason("unknown output format kind %q", o.Format.Kind)
}

// templateValue gives a template numbers it can both print and compare,
// in place: a whole number is an int (a *big.Int past int64), a decimal
// a float64 that prints without an exponent (text/template prints the
// float64 123456789.5 as 1.234567895e+08), or, when a float64 cannot hold
// the decimal, the server's text.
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
	case json.Number:
		if i, ok := new(big.Int).SetString(t.String(), 10); ok {
			if i.IsInt64() {
				return int(i.Int64())
			}
			return i
		}
		if f, err := t.Float64(); err == nil && sameValue(strconv.FormatFloat(f, 'g', -1, 64), t.String()) {
			return decimal(f)
		}
		return t
	case float64:
		if t == math.Trunc(t) && math.Abs(t) <= jqx.MaxExact {
			return int(t)
		}
		return decimal(t)
	}
	return v
}

// decimal is a float64 that prints in plain digits.
type decimal float64

func (d decimal) String() string { return strconv.FormatFloat(float64(d), 'f', -1, 64) }

// sameValue reports whether two number texts are the same number.
func sameValue(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	return ok1 && ok2 && x.Cmp(y) == 0
}

// yamlValue turns ordered objects into map slices, so YAML keeps the key
// order, and numbers into their JSON text, unquoted: a json.Number as the
// server wrote it (98765432109876543210 is no float), a jq result's number
// as JSON writes it.
func yamlValue(v any) any {
	switch t := v.(type) {
	case *Object:
		ms := make(yaml.MapSlice, 0, len(t.Keys))
		for _, k := range t.Keys {
			ms = append(ms, yaml.MapItem{Key: k, Value: yamlValue(t.Values[k])})
		}
		return ms
	case map[string]any:
		o, _ := asObject(t)
		return yamlValue(o)
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = yamlValue(x)
		}
		return out
	case json.Number:
		return yamlNumber(t.String())
	case float64, int, *big.Int:
		if b, err := marshal(t); err == nil {
			return yamlNumber(b)
		}
	}
	return v
}

// yamlNumber is a number's JSON text, which YAML reads as the same number.
type yamlNumber string

// MarshalYAML writes the text as it is.
func (n yamlNumber) MarshalYAML() ([]byte, error) { return []byte(n), nil }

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
		res, err := jqx.Run(path, Exact(r), nil)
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

// templateSafe are text/template's reasons that hold no value of the data
// (a field, function or type name of the template); any other reason may
// quote one ("range can't iterate over <value>").
var templateSafe = []*regexp.Regexp{
	regexp.MustCompile(`^can't evaluate field [\w]+ in type [\w.\[\]{}* ]+$`),
	regexp.MustCompile(`^nil pointer evaluating [\w.\[\]{}* ]+$`),
	regexp.MustCompile(`^incompatible types for comparison$`),
	regexp.MustCompile(`^wrong number of args for \w+: want \d+ got \d+$`),
	regexp.MustCompile(`^wrong type for value; expected [\w.\[\]{}* ]+; got [\w.\[\]{}* ]+$`),
}

// templateAt is where a template stopped: the action it ran.
var templateAt = regexp.MustCompile(`executing "[^"]*" at <([^>]*)>: (.*)$`)

// templateError is a template's run error without a value of the data:
// the action it stopped at and a reason that holds no value.
func templateError(err error) error {
	if err == nil {
		return nil
	}
	m := templateAt.FindStringSubmatch(err.Error())
	if m == nil {
		return reason("template format: it could not run over the answer (details not shown)")
	}
	why := "it could not run over the value there (details not shown)"
	if strings.HasPrefix(m[2], "range can't iterate over ") {
		why = "range can't iterate over the value there (details not shown)"
	}
	for _, re := range templateSafe {
		if re.MatchString(m[2]) {
			why = m[2]
		}
	}
	if name, _, ok := strings.Cut(m[2], ":"); ok && strings.HasPrefix(name, "error calling ") && !strings.ContainsAny(name, "\"'({[") {
		why = name + " (details not shown)"
	}
	return reason("template format: at <%s>: %s", m[1], why)
}
