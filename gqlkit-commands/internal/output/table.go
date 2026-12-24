package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mattn/go-runewidth"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ErrNoColumns is a table of rows that have no plain field to show (every
// field an object or a list): it would print only blank lines.
var ErrNoColumns = errors.New("the rows have no plain fields to show in a table")

// ErrColumn is a column that cannot read a row (a jq path over a value
// that is not an object): the rows do not fit the table's columns.
var ErrColumn = errors.New("a row does not fit the table's columns")

// tableLayout is a table's rows, its columns and whether it has a header
// row: a table of plain values (a scalar answer, a list of strings) has
// none, as there is no field to name.
func tableLayout(data any, o Options) (rows []any, cols []commandspec.Column, header bool, err error) {
	from, cols := o.From, o.Columns
	if o.Format.From != "" {
		from = o.Format.From
	}
	if len(o.Format.Columns) > 0 {
		cols = o.Format.Columns
	}
	rows, err = rowsOf(data, from, o)
	if err != nil {
		return nil, nil, false, err
	}
	header = !o.NoHeaders
	if len(cols) == 0 {
		var keyed bool
		if !o.Records && !listAt(data, from) {
			// One object, not a list of one: a list's rows are rows.
			rows, keyed = keyedRows(rows)
		}
		var order []string
		if !keyed {
			_, list := Plain(data).([]any)
			order = selectionOrder(o.Selection, from, list)
		}
		rows = shownKeys(rows)
		var values bool
		cols, values = scalarColumns(rows, o.MaxColumns, order, o.Fields)
		if values {
			header = false
		}
	}
	if len(cols) == 0 {
		return nil, nil, false, ErrNoColumns
	}
	return rows, cols, header, nil
}

// TableFits reports whether data has something to show as a table with o:
// columns of its own, or rows with at least one plain field.
func TableFits(data any, o Options) bool {
	_, _, _, err := tableLayout(data, o)
	return !errors.Is(err, ErrNoColumns)
}

func writeTable(w io.Writer, data any, o Options) error {
	rows, cols, header, err := tableLayout(data, o)
	if err != nil {
		return err
	}
	var lines [][]string
	if header {
		titles := make([]string, len(cols))
		for i, c := range cols {
			titles[i] = Printable(c.Title)
		}
		lines = append(lines, titles)
	}
	for _, r := range rows {
		cells := make([]string, len(cols))
		if isMask(r, o.Mask) {
			// A secret row: the mask stands for it, whatever the columns.
			cells[0] = o.Mask
			lines = append(lines, cells)
			continue
		}
		pr, er := Plain(r), Exact(r)
		for i, c := range cols {
			row := er
			if c.Func != nil {
				row = pr // a Go function takes float64 numbers (Column.Func)
			}
			s, err := columnCell(c, row, o)
			if err != nil {
				return &Reason{Text: ErrColumn.Error(), Err: err, Kind: ErrColumn}
			}
			if c.Width > 0 && displayWidth.StringWidth(s) > c.Width {
				s = displayWidth.Truncate(s, c.Width, "…")
			}
			cells[i] = s
		}
		lines = append(lines, cells)
	}
	// Each column is as wide as its widest cell on a terminal (a CJK
	// character or an emoji takes two columns, a combining mark none),
	// plus two spaces; the padding left at the line ends is trimmed, so
	// empty trailing cells of one row still line up with filled ones of
	// another (a union list).
	widths := make([]int, len(cols))
	for _, cells := range lines {
		for i, c := range cells {
			widths[i] = max(widths[i], displayWidth.StringWidth(c))
		}
	}
	var buf bytes.Buffer
	for _, cells := range lines {
		var line strings.Builder
		for i, c := range cells {
			line.WriteString(c)
			line.WriteString(strings.Repeat(" ", widths[i]+tablePadding-displayWidth.StringWidth(c)))
		}
		buf.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	_, err = w.Write(buf.Bytes())
	return err
}

// tablePadding is the spaces between two table columns.
const tablePadding = 2

// displayWidth measures text in terminal columns: East Asian wide and
// fullwidth characters and emoji take two, combining marks none. Ambiguous
// characters take one whatever the locale, so a table prints the same
// everywhere.
var displayWidth = &runewidth.Condition{EastAsianWidth: false}

// Printable is text on one line of a terminal: line breaks and tabs are
// spaces, and other control characters are dropped, so an answer can
// neither break a table's rows nor send the terminal commands.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, ShownText(s))
}

// Visible is a value in a question on a terminal, with each character that
// could act on the terminal, end the line or turn the text around written as
// its Go escape (\x1b, \r, \u202e): the person must see that it is there, as
// the question asks about this value and no other.
func Visible(s string) string { return visible(s, "") }

// VisibleText is Visible of a whole question, whose own line breaks and tabs
// stay.
func VisibleText(s string) string { return visible(s, "\n\t") }

func visible(s, keep string) string {
	var b strings.Builder
	for _, r := range s {
		if !strings.ContainsRune(keep, r) && (unicode.IsControl(r) || turns(r)) {
			q := strconv.QuoteRuneToASCII(r)
			b.WriteString(q[1 : len(q)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// turns reports whether r changes the direction of the text around it, or
// starts a new line or paragraph.
func turns(r rune) bool {
	return r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' || r == '\u2028' || r == '\u2029'
}

// columnCell is one cell: the column's Go function over the row, else its
// jq path, several results joined with commas.
func columnCell(c commandspec.Column, row any, o Options) (string, error) {
	if c.Func != nil {
		return Printable(funcCell(c.Func, row, o.Mask)), nil
	}
	res, err := jqx.Run(c.Path, row, nil)
	if err != nil && HoldsMask(row, o.Mask) {
		return o.Mask, nil
	}
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(res))
	for _, x := range res {
		parts = append(parts, cell(x, o))
	}
	return Printable(strings.Join(parts, ",")), nil
}

// funcCell is the cell a Go function computes. One that panics over a row
// with a mask in it met the mask where it takes an object or a list
// (row["owner"].(map[string]any)): its cell is the mask, as a path's is,
// since the request has run by now.
func funcCell(f commandspec.ColumnFunc, row any, mask string) (text string) {
	defer func() {
		if p := recover(); p != nil {
			if !HoldsMask(row, mask) {
				panic(p)
			}
			text = mask
		}
	}()
	m, _ := row.(map[string]any)
	return f(m)
}

// asObject is an ordered object, or a plain one (a --jq result) with its
// keys sorted.
func asObject(v any) (*Object, bool) {
	switch t := v.(type) {
	case *Object:
		return t, true
	case map[string]any:
		return &Object{Keys: slices.Sorted(maps.Keys(t)), Values: t}, true
	}
	return nil, false
}

// keyedRows turns one object whose every value is an object (counts per
// user, say; never a list of one, nor Options.Records) into one row per key: a KEY field first, then the inner
// fields; keyed is true then. Anything else is returned as it is.
func keyedRows(rows []any) ([]any, bool) {
	if len(rows) != 1 {
		return rows, false
	}
	o, ok := asObject(rows[0])
	if !ok || len(o.Keys) == 0 {
		return rows, false
	}
	inners, outer := make([]*Object, len(o.Keys)), keyColumn
	for i, k := range o.Keys {
		if inners[i], ok = asObject(o.Values[k]); !ok {
			return rows, false
		}
	}
	// A field of the inner objects may have the name: "_key" has the title
	// too.
	for slices.ContainsFunc(inners, func(o *Object) bool { _, has := o.Values[outer]; return has }) {
		outer = "_" + outer
	}
	out := make([]any, 0, len(o.Keys))
	for i, k := range o.Keys {
		inner := inners[i]
		row := &Object{Keys: append([]string{outer}, inner.Keys...), Values: map[string]any{outer: k}}
		for _, ik := range inner.Keys {
			row.Values[ik] = inner.Values[ik]
		}
		out = append(out, row)
	}
	return out, true
}

// listAt reports whether the rows at path (Items) come from a list: the
// value there is one, or the path reads one field of each element.
func listAt(data any, path string) bool {
	switch {
	case path == "" || path == ".":
	case fieldPath.MatchString(path):
		if _, list := data.([]any); !list {
			data = at(data, path)
		}
	default:
		return true
	}
	_, list := data.([]any)
	return list
}

// keyColumn is the field keyedRows adds for the outer key.
const keyColumn = "key"

// scalarColumns are the top-level scalar fields of the rows, each row's in
// the selection's order (fields order does not name after, as answered),
// in the order they first appear: every row's, so a list of mixed types (a
// union or an interface) shows each type's fields, not only the first
// row's. Rows that
// are no objects (plain values, or none) are one VALUE column, and values
// is true: such a table has no header row. fields, where a document says
// them, decide which fields are columns, and name those of no rows.
func scalarColumns(rows []any, max int, order []string, fields []Field) (cols []commandspec.Column, values bool) {
	seen := map[string]bool{}
	kinds := make(map[string]FieldKind, len(fields))
	for _, f := range fields {
		kinds[f.Key] = f.Kind
	}
	column := func(key string, v any) bool {
		_, list := v.([]any)
		_, object := asObject(v)
		if kind, asked := kinds[key]; asked {
			return kind == FieldPlain || kind == FieldLeaf && !list
		}
		return !list && !object
	}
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
		for _, k := range inOrder(keys, order) {
			if seen[k] {
				continue
			}
			if !column(k, values[k]) {
				continue
			}
			seen[k] = true
			if max > 0 && len(cols) == max {
				continue
			}
			cols = append(cols, commandspec.ColumnFromKey(k))
		}
	}
	if objects == 0 {
		for _, f := range fields {
			if f.Always && f.Kind != FieldNested && (max <= 0 || len(cols) < max) {
				cols = append(cols, commandspec.ColumnFromKey(f.Key))
			}
		}
		if len(cols) > 0 {
			return cols, false
		}
		return []commandspec.Column{{Title: "VALUE", Path: "."}}, true
	}
	return cols, false
}

// cell renders one table value.
func cell(v any, o Options) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return timeCell(t, o)
	case json.Number:
		return t.String() // the digits the server wrote
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	b, _ := marshal(v)
	return string(b)
}

// timeCell renders an RFC 3339 time per Options.TimeMode; other strings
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
	return Relative(now(), t)
}

// Units of a relative time, rounded as people say them.
const (
	day   = 24 * time.Hour
	month = 30 * day
)

// Relative renders how long before now t is: "just now", "5m ago", "3h
// ago", "2d ago", or "in 3h" for a time ahead. Years are the calendar's,
// from the two times: a time.Duration ends at 292 of them.
func Relative(now, t time.Time) string {
	prefix, suffix, from, to := "", " ago", t.UTC(), now.UTC()
	if t.After(now) {
		prefix, suffix, from, to = "in ", "", to, from
	}
	years := to.Year() - from.Year()
	if from.AddDate(years, 0, 0).After(to) {
		years--
	}
	d := to.Sub(from) // read only below 2 years
	n, unit := 0, ""
	switch {
	case years >= 2:
		n, unit = years, "y"
	case d < time.Minute && prefix != "":
		return "in a moment"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		n, unit = int(d/time.Minute), "m"
	case d < 2*day:
		n, unit = int(d/time.Hour), "h"
	case d < 2*month:
		n, unit = int(d/day), "d"
	default:
		n, unit = int(d/month), "mo"
	}
	return prefix + strconv.Itoa(n) + unit + suffix
}
