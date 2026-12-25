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
	"fmt"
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
	// Cols are the columns: "path" or "TITLE=path".
	Cols []string
}

// AnnotationName is "Table".
func (Table) AnnotationName() string { return "Table" }

// Columns is a table of the answer: a row per element of a list, one row for
// an object. A column is a path in the row ("owner.name"), with its own title
// as "OWNER=owner.name". A path through a list joins its values with commas.
func Columns(columns ...string) Table { return Table{Cols: columns} }

// Rows is Columns for rows that are inside the answer, at path.
func Rows(path string, columns ...string) Table { return Table{Path: path, Cols: columns} }

type extension struct{ cligen.DefaultExtension }

// Extension is the table extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("table").ParseFS(files, "table.tmpl"))}
}

func (extension) Checks() []func(*cligen.Graph) error { return []func(*cligen.Graph) error{check} }

// check gives every column its title, and refuses a table without columns, and a column the query does not ask
// for: it would be empty on every row.
func check(g *cligen.Graph) error {
	for _, op := range g.Operations {
		for _, a := range op.Args {
			if a.Flag == "json" {
				return fmt.Errorf("table: %s of %s has the flag --json, which this extension gives every command: set another Flag", a.Name, op.Name)
			}
		}
		t, ok := op.Annotations["Table"].(Table)
		if !ok {
			continue
		}
		if len(t.Cols) == 0 {
			return fmt.Errorf("table: %s has no columns", op.Name)
		}
		titled := make([]string, len(t.Cols))
		for i, col := range t.Cols {
			title, path, ok := strings.Cut(col, "=")
			if !ok {
				path = col
				title = strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(util.ToSnakeCase(col[strings.LastIndex(col, ".")+1:]), "_", " ")))
			}
			titled[i] = title + "=" + path
			if t.Path != "" {
				path = t.Path + "." + path
			}
			if _, err := op.FieldType(path); err != nil {
				return fmt.Errorf("table: %w", err)
			}
		}
		op.Annotations["Table"] = Rows(t.Path, titled...)
	}
	return nil
}
