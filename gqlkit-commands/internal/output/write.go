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
	"unicode"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Renderer is a format written in Go (a "go" kind format).
type Renderer func(w io.Writer, data any) error

// ErrLine is a value a lines format cannot print: it has a line break, so
// it would read as two.
var ErrLine = errors.New("a value does not fit one line")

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
	// Next marks a value that follows another one on the same output (a
	// --jq expression with several results, a second c.Print): YAML starts
	// a new document, or the two would read as one.
	Next bool
	// Partial marks an answer that is not whole, whose error is said after
	// it: a row that is null there is one the server could not give, so
	// only JSON and YAML show its place.
	Partial bool
	// Mask is the text a masked secret prints as. A format that reads a
	// field of one (a row, an object in it) prints the mask for it.
	Mask string
	// NullsAsEmpty is told how many values are null where the format can
	// only write empty text.
	NullsAsEmpty func(n int)
	// Renderers are the registered go formats.
	Renderers map[string]Renderer
}

// Write writes data (an ordered value or a plain one) in the format.
func Write(w io.Writer, data any, o Options) error {
	switch o.Format.Kind {
	case commandspec.FormatJSON, "":
		return writeJSON(w, data, o.Pretty)
	case commandspec.FormatYAML:
		return writeYAML(w, data, o.Next)
	case commandspec.FormatTable:
		return writeTable(w, data, o)
	case commandspec.FormatKeyValue:
		return writeKeyValue(w, data, o)
	case commandspec.FormatLines:
		return writeLines(w, data, o)
	case commandspec.FormatTemplate:
		t, err := template.New("output").Parse(o.Format.Text)
		if err != nil {
			return &Reason{Text: "template format", Err: err}
		}
		return templateError(executeMasked(t, w, templateValue(Exact(givenRows(data, o))), o))
	case commandspec.FormatGo:
		r, ok := o.Renderers[o.Format.Name]
		if !ok {
			return reason("output format %q is not registered (app.Format)", o.Format.Name)
		}
		if err := r(w, givenRows(data, o)); err != nil {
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

// lineBreaks are the characters that end a line, or a value, for what
// reads lines: \n for all, \r for Python and Node, a zero byte for xargs,
// which drops the rest of the value.
const lineBreaks = "\r\n\x00"

// writeLines prints one value per line, a null none. A value that a reader
// of lines would take as two is refused, and nothing is printed.
func writeLines(w io.Writer, data any, o Options) error {
	path := o.Format.Path
	rows, err := rowsOf(data, "", o)
	if err != nil {
		return err
	}
	var out strings.Builder
	for _, r := range rows {
		if isMask(r, o.Mask) {
			out.WriteString(o.Mask + "\n")
			continue
		}
		res, err := jqx.Run(path, Exact(r), nil)
		if err != nil && HoldsMask(r, o.Mask) {
			res, err = []any{o.Mask}, nil
		}
		if err != nil {
			return err
		}
		for _, x := range res {
			if x == nil {
				continue
			}
			line, err := lineText(x)
			if err != nil {
				return err
			}
			if strings.ContainsAny(line, lineBreaks) {
				return &Reason{Kind: ErrLine, Text: fmt.Sprintf("a row's value (%s) has a line break or a zero byte, and this format prints one value per line", source(path))}
			}
			out.WriteString(line + "\n")
		}
	}
	_, err = io.WriteString(w, out.String())
	return err
}

// WriteText prints a plain value (a scalar, or a list of them, one after
// another) as it is, with no quotes. On a terminal the characters that
// could act on it are dropped; a line break and a tab stay.
func WriteText(w io.Writer, data any, terminal bool) error {
	var out strings.Builder
	for _, x := range asList(data) {
		text, err := lineText(x)
		if err != nil {
			return err
		}
		if terminal {
			text = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) && r != '\n' && r != '\t' {
					return -1
				}
				return r
			}, text)
		}
		out.WriteString(text + "\n")
	}
	_, err := io.WriteString(w, out.String())
	return err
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
