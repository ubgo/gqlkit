package output

import (
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// Column is one column of a table: a jq path in a row, or a function of the app.
type Column struct {
	Title, Path string
	Cell        func(row map[string]any) string
}

// displayWidth measures text in terminal columns: a CJK character or an emoji
// takes two, a combining mark none. Ambiguous ones take one whatever the
// locale, so a table is the same everywhere.
var displayWidth = &runewidth.Condition{EastAsianWidth: false}

const padding = 2

func writeTable(w io.Writer, v any, cols []Column, o Options) error {
	rows := rowsOf(v)
	if len(rows) > 0 && !slices.ContainsFunc(rows, isObject) {
		return writePlain(w, rows)
	}
	if o.PlainColumns || len(cols) == 0 || !fits(rows, o.ColumnKeys) {
		cols = plainColumns(rows)
		if len(cols) == 0 && len(rows) > 0 {
			return ErrNoColumns
		}
	}
	var lines [][]string
	if !o.NoHeaders && len(cols) > 0 {
		titles := make([]string, len(cols))
		for i, c := range cols {
			titles[i] = OneLine(c.Title)
		}
		lines = append(lines, titles)
	}
	for _, r := range rows {
		cells := make([]string, len(cols))
		for i, c := range cols {
			text, err := c.text(r, o)
			if err != nil {
				return err
			}
			cells[i] = OneLine(text)
		}
		lines = append(lines, cells)
	}
	return writeLines(w, lines, len(cols))
}

func isObject(v any) bool { _, ok := asObject(v); return ok }

// writePlain writes rows that are no objects (a text, a list of them), one a
// line and without a title: there is no field to name.
func writePlain(w io.Writer, rows []any) error {
	for _, r := range rows {
		if _, err := io.WriteString(w, Text(r)+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// writeLines writes the cells of each line in columns of one width.
func writeLines(w io.Writer, lines [][]string, cols int) error {
	widths := make([]int, cols)
	for _, cells := range lines {
		for i, c := range cells {
			widths[i] = max(widths[i], displayWidth.StringWidth(c))
		}
	}
	for _, cells := range lines {
		var line strings.Builder
		for i, c := range cells {
			line.WriteString(c + strings.Repeat(" ", widths[i]+padding-displayWidth.StringWidth(c)))
		}
		if _, err := io.WriteString(w, strings.TrimRight(line.String(), " ")+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// fits is whether every row has the fields the columns were made for.
func fits(rows []any, keys []string) bool {
	for _, r := range rows {
		obj, ok := asObject(r)
		if !ok {
			return r == nil
		}
		for _, k := range keys {
			if _, has := obj.Values[k]; !has {
				return false
			}
		}
	}
	return true
}

// SharedKeys are the fields every row of an answer has.
func SharedKeys(v any, o Options) []string {
	v, err := under(v, o)
	if err != nil {
		return nil
	}
	var shared []string
	first := true
	for _, r := range rowsOf(v) {
		obj, ok := asObject(r)
		switch {
		case !ok:
		case first:
			shared, first = slices.Clone(obj.Keys), false
		default:
			shared = slices.DeleteFunc(shared, func(k string) bool { _, has := obj.Values[k]; return !has })
		}
	}
	return shared
}

// plainColumns are the fields of the rows that hold no object and no list, in
// the order they first appear: rows of several types show the fields of each.
func plainColumns(rows []any) []Column {
	var cols []Column
	seen := map[string]bool{}
	for _, r := range rows {
		obj, ok := asObject(r)
		if !ok {
			continue
		}
		for _, k := range obj.Keys {
			if _, list := obj.Values[k].([]any); list || seen[k] || isObject(obj.Values[k]) {
				continue
			}
			seen[k] = true
			cols = append(cols, Column{Title: title(k), Path: "." + strconv.Quote(k)})
		}
	}
	return cols
}

// title is a field's name as a title: "createdAt" is "CREATED AT".
func title(field string) string {
	var b strings.Builder
	var before rune
	for _, r := range field {
		if unicode.IsUpper(r) && unicode.IsLower(before) || r == '_' {
			b.WriteByte(' ')
		}
		if r != '_' {
			b.WriteRune(unicode.ToUpper(r))
		}
		before = r
	}
	return strings.TrimSpace(b.String())
}

// text is one cell. A row that is the mask, or null, has it for every column.
func (c Column) text(row any, o Options) (string, error) {
	obj, ok := asObject(row)
	if !ok {
		return Text(row), nil
	}
	if c.Cell != nil {
		return c.app(ForGo(obj).(map[string]any), o), nil
	}
	if name, ok := strings.CutPrefix(c.Path, "."); ok {
		if v, has := obj.Values[strings.Trim(name, `"`)]; has {
			return cell(v, o.Now), nil // the common path, with the order of an object's keys kept
		}
	}
	res, err := pathIn(row, c.Path, o)
	if err != nil {
		return "", err
	}
	texts := make([]string, len(res))
	for i, x := range res {
		texts[i] = cell(x, o.Now)
	}
	return strings.Join(texts, ","), nil
}

// app is what a function of the app makes of a row. One that panics because the
// mask stands where it takes an object gives the mask: the request has run.
func (c Column) app(row map[string]any, o Options) (text string) {
	defer func() {
		if p := recover(); p != nil {
			if o.Mask == "" || !holds(row, o.Mask) {
				panic(p)
			}
			text = o.Mask
		}
	}()
	return c.Cell(row)
}

// cell is a value in a table; a time is how long ago it was.
func cell(v any, now time.Time) string {
	s, ok := v.(string)
	if !ok {
		if n, isNumber := v.(json.Number); isNumber {
			return n.String()
		}
		return Text(v)
	}
	if len(s) < len("2006-01-02T15:04:05Z") || s[10] != 'T' {
		return s
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return relative(now, t)
	}
	return s
}

const (
	day   = 24 * time.Hour
	month = 30 * day
)

// relative is how long before now t is: "just now", "5m ago", or "in 3h". Years
// are the calendar's, since a time.Duration ends at 292 of them.
func relative(now, t time.Time) string {
	prefix, suffix, from, to := "", " ago", t.UTC(), now.UTC()
	if t.After(now) {
		prefix, suffix, from, to = "in ", "", to, from
	}
	years := to.Year() - from.Year()
	if from.AddDate(years, 0, 0).After(to) {
		years--
	}
	d := to.Sub(from)
	n, unit := int(d/month), "mo"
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
	}
	return prefix + strconv.Itoa(n) + unit + suffix
}
