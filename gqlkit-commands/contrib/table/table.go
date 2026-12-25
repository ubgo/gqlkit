// Package table adds -o table to a command, with the columns the project
// chooses:
//
//	g.Op("projects").Annotate(table.Columns("id", "name", "OWNER=owner.name"))
//	g.Op("search").Annotate(table.Rows("hits", "id", "title"))
//
//	cligen.Extensions(table.Extension())
//
// The default stays JSON. The root command gets --json, the same as -o json,
// for a program that makes the table its default.
package table

import (
	"embed"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
)

//go:embed table.tmpl
var files embed.FS

// Table is the annotation; make one with Columns or Rows.
type Table struct {
	// Path is where the rows are below the root field; empty: the answer.
	Path string
	// Cols are the columns: "TITLE=path".
	Cols []string
}

// AnnotationName is "Table".
func (Table) AnnotationName() string { return "Table" }

// Columns is a table of the answer: a row per element of a list, one row for
// an object. A column is a path in the row ("owner.name"), with its own title
// as "OWNER=owner.name". A path through a list joins its values with commas.
func Columns(columns ...string) Table { return Rows("", columns...) }

// Rows is Columns for rows that are inside the answer, at path.
func Rows(path string, columns ...string) Table {
	t := Table{Path: path}
	for _, col := range columns {
		if !strings.Contains(col, "=") {
			title := util.ToSnakeCase(col[strings.LastIndex(col, ".")+1:])
			col = strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(title, "_", " "))) + "=" + col
		}
		t.Cols = append(t.Cols, col)
	}
	return t
}

type extension struct{ cligen.DefaultExtension }

// Extension is the table extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("table").ParseFS(files, "table.tmpl"))}
}
