package commandspec

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Column is one table column: a title and either a jq path into each item
// (ColumnFromPath builds one from a field name) or a Go function that
// computes the cell from the item.
type Column struct {
	Title string `json:"title"`
	Path  string `json:"path,omitempty"`
	// Func computes the cell from the item (the row as plain JSON values:
	// objects are map[string]any, numbers float64). It wins over Path. It
	// must be a top-level function of an importable package: the
	// generator writes a reference to it into the command list.
	Func  ColumnFunc `json:"-"`
	Width int        `json:"width,omitempty"`
}

// ColumnFunc computes one table cell from a row. A number in the row is a
// float64, whatever number the server wrote, where its field is an Int or a
// Float; of any other type, or under --select, one past 2^53 is an int or a
// *big.Int, so no digit is lost. A secret in the row is its
// mask, a string, also where the answer has an object or a list.
type ColumnFunc func(row map[string]any) string

// ColumnFromFunc builds a computed column.
func ColumnFromFunc(title string, f ColumnFunc) Column {
	return Column{Title: title, Func: f}
}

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
	return out
}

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

// ColumnFromKey builds the column of one key of an object, whatever is in
// it: "updatedAt" as ColumnFromPath does, and a key that is no plain name
// ("north east", "p.95", "7d") as it stands, {P.95, ."p.95"}.
func ColumnFromKey(key string) Column {
	if IsFieldName(key) && !strings.Contains(key, ".") {
		return ColumnFromPath(key)
	}
	quoted, _ := json.Marshal(key) // jq reads a JSON text as itself
	title := strings.ToUpper(key)
	if strings.TrimSpace(key) == "" {
		title = string(quoted)
	}
	return Column{Title: title, Path: "." + string(quoted)}
}

// ColumnFromPath builds a column from a field name or jq (FieldPath): "updatedAt"
// becomes {UPDATED, .updatedAt}. A trailing "At" is dropped from the title.
func ColumnFromPath(s string) Column {
	path := FieldPath(s)
	name := strings.Trim(path[strings.LastIndex(path, ".")+1:], `"`)
	words := CamelWords(name)
	if len(words) > 1 && words[len(words)-1] == "at" {
		words = words[:len(words)-1]
	}
	return Column{Title: strings.ToUpper(cmp.Or(strings.Join(words, " "), name)), Path: path}
}
