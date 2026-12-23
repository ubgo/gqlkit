package commandspec

import (
	"regexp"
	"strings"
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

// ColumnFunc computes one table cell from a row. A secret in the row is its
// mask, a string, also where the answer has an object or a list.
type ColumnFunc func(row map[string]any) string

// ColumnFromFunc builds a computed column.
func ColumnFromFunc(title string, f ColumnFunc) Column {
	return Column{Title: title, Func: f}
}

// Columns builds columns, each from a field name ("updatedAt"), a jq path
// (".customer.email") or a title and a path ("USER=.user.name"). A spec that
// starts with "." is always a path, so a jq path may hold an "=".
func Columns(specs ...string) []Column {
	out := make([]Column, len(specs))
	for i, s := range specs {
		title, path, ok := strings.Cut(s, "=")
		if !ok || strings.HasPrefix(s, ".") {
			out[i] = ColumnFromPath(s)
			continue
		}
		if fieldName.MatchString(path) {
			path = "." + path
		}
		out[i] = Column{Title: title, Path: path}
	}
	return out
}

// fieldName matches a bare field name, which as a jq path needs a dot.
var fieldName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ColumnFromPath builds a column from a bare field name or jq path: "updatedAt"
// becomes {UPDATED, .updatedAt}. A trailing "At" is dropped from the title.
func ColumnFromPath(s string) Column {
	path := s
	if !strings.HasPrefix(path, ".") {
		path = "." + path
	}
	name := path[strings.LastIndex(path, ".")+1:]
	words := CamelWords(name)
	if len(words) > 1 && words[len(words)-1] == "at" {
		words = words[:len(words)-1]
	}
	return Column{Title: strings.ToUpper(strings.Join(words, " ")), Path: path}
}
