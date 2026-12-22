package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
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

// simplePath is a jq path of plain field names (".values", ".a.b").
var simplePath = regexp.MustCompile(`^(\.[A-Za-z_][A-Za-z0-9_]*)+$`)

// items is the list a table or keyvalue format shows: from's result, else
// the value itself when it is a list, else the value as one row.
func items(data any, from string) ([]any, error) {
	if simplePath.MatchString(from) {
		v := data
		for _, f := range strings.Split(from[1:], ".") {
			o, ok := v.(*Object)
			if !ok {
				v = nil
				break
			}
			v = o.Values[f]
		}
		if arr, ok := v.([]any); ok {
			return arr, nil
		}
		if v != nil {
			return []any{v}, nil
		}
	}
	if from != "" && from != "." {
		res, err := jqx.Run(from, Plain(data), nil)
		if err != nil {
			return nil, err
		}
		if len(res) == 1 {
			if arr, ok := res[0].([]any); ok {
				return arr, nil
			}
		}
		return res, nil
	}
	if arr, ok := data.([]any); ok {
		return arr, nil
	}
	if data == nil {
		return nil, nil
	}
	return []any{data}, nil
}

func writeTable(w io.Writer, data any, o Options) error {
	from, cols := o.From, o.Columns
	if o.Format.From != "" {
		from = o.Format.From
	}
	if len(o.Format.Columns) > 0 {
		cols = o.Format.Columns
	}
	rows, err := items(data, from)
	if err != nil {
		return err
	}
	if len(cols) == 0 {
		rows = keyedRows(rows)
		cols = scalarColumns(rows, o.MaxColumns)
	}
	// Every cell, the last included, ends with a tab, so empty trailing
	// cells of one row still line up with filled ones of another (a union
	// list); the padding left at the line ends is trimmed after.
	var buf bytes.Buffer
	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	if !o.NoHeaders {
		titles := make([]string, len(cols))
		for i, c := range cols {
			titles[i] = c.Title
		}
		fmt.Fprintln(tw, strings.Join(titles, "\t")+"\t")
	}
	for _, r := range rows {
		cells := make([]string, len(cols))
		pr := Plain(r)
		for i, c := range cols {
			s, err := columnCell(c, pr, o)
			if err != nil {
				return err
			}
			if c.Width > 0 && len([]rune(s)) > c.Width {
				s = string([]rune(s)[:c.Width-1]) + "…"
			}
			cells[i] = s
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t")+"\t")
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, line := range strings.SplitAfter(buf.String(), "\n") {
		if line == "" {
			continue
		}
		if _, err := io.WriteString(w, strings.TrimRight(line, " \n")+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// columnCell is one cell: the column's Go function over the row, else its
// jq path, several results joined with commas.
func columnCell(c commandspec.Column, row any, o Options) (string, error) {
	if c.Func != nil {
		m, _ := row.(map[string]any)
		return c.Func(m), nil
	}
	res, err := jqx.Run(c.Path, row, nil)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(res))
	for _, x := range res {
		parts = append(parts, cell(x, o))
	}
	return strings.Join(parts, ","), nil
}

// keyedRows turns one object whose every value is an object (counts per
// user, say) into one row per key: a KEY field first, then the inner
// fields. Anything else is returned as it is.
func keyedRows(rows []any) []any {
	if len(rows) != 1 {
		return rows
	}
	o, ok := rows[0].(*Object)
	if !ok || len(o.Keys) == 0 {
		return rows
	}
	out := make([]any, 0, len(o.Keys))
	for _, k := range o.Keys {
		inner, ok := o.Values[k].(*Object)
		if !ok {
			return rows
		}
		row := &Object{Keys: append([]string{keyColumn}, inner.Keys...), Values: map[string]any{keyColumn: k}}
		for _, ik := range inner.Keys {
			row.Values[ik] = inner.Values[ik]
		}
		out = append(out, row)
	}
	return out
}

// keyColumn is the field keyedRows adds for the outer key.
const keyColumn = "key"

// scalarColumns are the top-level scalar fields of the rows, in the order
// they first appear: every row's, so a list of mixed types (a union or an
// interface) shows each type's fields, not only the first row's.
func scalarColumns(rows []any, max int) []commandspec.Column {
	var cols []commandspec.Column
	seen := map[string]bool{}
	objects := 0
	for _, r := range rows {
		var keys []string
		var values map[string]any
		switch o := r.(type) {
		case *Object:
			keys, values = o.Keys, o.Values
		case map[string]any:
			values = o
			keys = slices.Sorted(maps.Keys(o))
		default:
			continue
		}
		objects++
		for _, k := range keys {
			if seen[k] {
				continue
			}
			switch values[k].(type) {
			case map[string]any, *Object, []any:
				continue
			}
			seen[k] = true
			if max > 0 && len(cols) == max {
				continue
			}
			cols = append(cols, commandspec.ColumnFromPath(k))
		}
	}
	if objects == 0 {
		return []commandspec.Column{{Title: "VALUE", Path: "."}}
	}
	return cols
}

// cell renders one table value.
func cell(v any, o Options) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return timeCell(t, o)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	b, _ := marshal(v)
	return string(b)
}

// timeCell renders an RFC 3339 time per output.table.time; other strings
// are returned as they are.
func timeCell(s string, o Options) string {
	if len(s) < 20 || s[10] != 'T' || o.TimeMode == commandspec.TimeRFC3339 || o.TimeMode == "" {
		return s
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	if o.TimeMode == commandspec.TimeLocal {
		return t.Local().Format("2006-01-02 15:04")
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	return Relative(now().Sub(t))
}

// Units of a relative time, rounded as people say them.
const (
	day   = 24 * time.Hour
	month = 30 * day
	year  = 365 * day
)

// Relative renders an age: "just now", "5m ago", "3h ago", "2d ago", or
// "in 3h" for a time ahead.
func Relative(d time.Duration) string {
	suffix := " ago"
	prefix := ""
	if d < 0 {
		d, suffix, prefix = -d, "", "in "
	}
	switch {
	case d < time.Minute:
		if prefix != "" {
			return "in a moment"
		}
		return "just now"
	case d < time.Hour:
		return prefix + strconv.Itoa(int(d/time.Minute)) + "m" + suffix
	case d < 2*day:
		return prefix + strconv.Itoa(int(d/time.Hour)) + "h" + suffix
	case d < 2*month:
		return prefix + strconv.Itoa(int(d/day)) + "d" + suffix
	case d < 2*year:
		return prefix + strconv.Itoa(int(d/month)) + "mo" + suffix
	}
	return prefix + strconv.Itoa(int(d/year)) + "y" + suffix
}

// field reads a key-value item's key or value: a field name, or a jq path
// when it starts with a dot.
func field(item any, name string) (string, error) {
	var v any
	if strings.HasPrefix(name, ".") {
		res, err := jqx.Run(name, Plain(item), nil)
		if err != nil {
			return "", err
		}
		if len(res) > 0 {
			v = res[0]
		}
	} else if o, ok := item.(*Object); ok {
		v = o.Values[name]
	} else if m, ok := item.(map[string]any); ok {
		v = m[name]
	}
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return t, nil
	case json.Number:
		return t.String(), nil
	}
	b, err := marshal(v)
	return string(b), err
}

func writeKeyValue(w io.Writer, data any, f commandspec.Format) error {
	rows, err := items(data, f.From)
	if err != nil {
		return err
	}
	type kv struct{ k, v string }
	pairs := make([]kv, 0, len(rows))
	for _, r := range rows {
		k, err := field(r, f.Key)
		if err != nil {
			return err
		}
		v, err := field(r, f.Value)
		if err != nil {
			return err
		}
		pairs = append(pairs, kv{k, v})
	}
	var b strings.Builder
	switch f.Style {
	case commandspec.KVJSON:
		obj := &Object{Values: map[string]any{}}
		for _, p := range pairs {
			obj.Set(p.k, p.v)
		}
		return writeJSON(w, obj, false)
	case commandspec.KVPlain:
		for _, p := range pairs {
			if strings.ContainsAny(p.v, "\r\n") {
				return fmt.Errorf("%w: %s has a line break, which the plain style cannot hold; use the dotenv style", ErrUsage, p.k)
			}
			b.WriteString(p.k + "=" + p.v + "\n")
		}
	case commandspec.KVYAML:
		for _, p := range pairs {
			q, _ := marshal(p.v)
			b.WriteString(p.k + ": " + string(q) + "\n")
		}
	case commandspec.KVShell:
		for _, p := range pairs {
			b.WriteString("export " + p.k + "='" + strings.ReplaceAll(p.v, "'", `'\''`) + "'\n")
		}
	default: // dotenv
		for _, p := range pairs {
			b.WriteString(p.k + "=" + QuoteDotenv(p.v) + "\n")
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
}

func writeLines(w io.Writer, data any, path string) error {
	rows, err := items(data, "")
	if err != nil {
		return err
	}
	for _, r := range rows {
		res, err := jqx.Run(path, Plain(r), nil)
		if err != nil {
			return err
		}
		for _, x := range res {
			if s, ok := x.(string); ok {
				fmt.Fprintln(w, s)
				continue
			}
			if x == nil {
				continue
			}
			b, _ := marshal(x)
			fmt.Fprintln(w, string(b))
		}
	}
	return nil
}

// safeBare reports whether r may appear in a dotenv value written bare.
func safeBare(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("_-.,:/@+=%^~", r)
}

// QuoteDotenv writes a value so dotenv readers (docker compose env_file
// and the common dotenv libraries) read it back exactly and never expand
// it: bare when it holds only safe characters, in single quotes (literal
// everywhere, line breaks included) when it has no single quote, else in
// double quotes with \ " $ and line breaks escaped, so compose does not
// expand a $.
func QuoteDotenv(v string) string {
	if v == "" {
		return "''"
	}
	if strings.IndexFunc(v, func(r rune) bool { return !safeBare(r) }) < 0 {
		return v
	}
	if !strings.Contains(v, "'") {
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\r", `\r`, "\n", `\n`)
	return `"` + r.Replace(v) + `"`
}
