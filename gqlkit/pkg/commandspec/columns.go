package commandspec

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Column is one table column: a title and either a jq path into each row
// (ColumnFromPath builds one from a field name) or the name of a function of
// the app's that makes the cell.
type Column struct {
	Title string
	Path  string
	// Code names the field of the generated Code struct that makes the cell
	// from the typed row: func(WidgetListRow) string. It stands instead of
	// Path.
	Code string
}

// ColumnFromFunc builds a column a function of Code computes.
func ColumnFromFunc(title, code string) Column { return Column{Title: title, Code: code} }

// Columns builds columns, each from a field name ("updatedAt"), jq
// (".customer.email") or a title and one of the two ("USER=.user.name"). A
// spec that starts with "." is always jq, and so is one whose first "=" is
// jq's own (`"x" == .kind`, or inside a text), not the end of a title.
func Columns(specs ...string) []Column {
	out := make([]Column, len(specs))
	for i, s := range specs {
		title, path, ok := strings.Cut(s, "=")
		if !ok || strings.HasPrefix(s, ".") || jqEquals(title, path) {
			out[i] = ColumnFromPath(s)
			continue
		}
		out[i] = Column{Title: title, Path: FieldPath(path)}
	}
	return wholeTitles(specs, out)
}

// wholeTitles gives the columns of two field names that end alike ("name" and
// "owner.name") the titles of their whole paths. A title an app wrote stays.
func wholeTitles(specs []string, columns []Column) []Column {
	seen := map[string]int{}
	for _, c := range columns {
		seen[c.Title]++
	}
	for i, s := range specs {
		if name := strings.TrimPrefix(s, "."); seen[columns[i].Title] > 1 && IsFieldName(name) {
			parts := strings.Split(name, ".")
			for j := range parts {
				parts[j] = titleOf(parts[j])
			}
			columns[i].Title = strings.Join(parts, " ")
		}
	}
	return columns
}

// titleOf is a field's name as a title, without a trailing "At".
func titleOf(name string) string {
	words := CamelWords(name)
	if len(words) > 1 && words[len(words)-1] == "at" {
		words = words[:len(words)-1]
	}
	return strings.ToUpper(cmp.Or(strings.Join(words, " "), name))
}

// jqField is the field that longer jq starts from: ".tags | join(\",\")".
var jqField = regexp.MustCompile(`^\s*(\.([A-Za-z_]\w*|"[^"]+"))+`)

// jqEquals reports whether the "=" between two texts is part of a jq
// expression: ==, != and the like, or one inside a quoted text.
func jqEquals(before, after string) bool {
	return strings.HasPrefix(after, "=") || strings.Contains(before, `"`) || before != "" && strings.ContainsRune("!<>|", rune(before[len(before)-1]))
}

// fieldName matches a field name, or names joined with dots ("owner.name"),
// written without the dot jq starts a path with. A name may hold a "-", as
// a key of a JSON scalar or of a handler's value may.
var fieldName = regexp.MustCompile(`^[\p{L}_][\p{L}\p{M}\p{N}_-]*(\.[\p{L}_][\p{L}\p{M}\p{N}_-]*)*$`)

// IsFieldName reports whether a text is a field's name ("name",
// "owner.name") where a name or jq may stand: a key-value format's Key and
// Value, a column of Columns. Any other text is jq.
func IsFieldName(text string) bool { return fieldName.MatchString(text) }

// FieldPath is the jq of a text that is a field's name or jq
// (IsFieldName): "owner.name" is .owner.name, and `"P_" + .key` itself.
func FieldPath(text string) string {
	if !IsFieldName(text) {
		return text
	}
	var path strings.Builder
	for _, name := range strings.Split(text, ".") {
		if strings.Contains(name, "-") || strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
			name = strconv.Quote(name)
		}
		path.WriteString("." + name)
	}
	return path.String()
}

// ColumnFromPath builds a column from a field name or jq (FieldPath): "updatedAt"
// becomes {UPDATED, .updatedAt}. A trailing "At" is dropped from the title, and
// longer jq has the title of the field it starts from.
func ColumnFromPath(s string) Column {
	path := FieldPath(s)
	at := cmp.Or(jqField.FindString(path), path)
	return Column{Title: titleOf(strings.Trim(at[strings.LastIndex(at, ".")+1:], `"`)), Path: path}
}
