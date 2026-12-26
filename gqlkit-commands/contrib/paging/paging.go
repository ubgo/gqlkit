// Package paging adds --all to a paged list: the command then reads every
// page and prints the server's answer of each, one after the other.
//
//	g.Op("projects").Annotate(paging.All(200))
//
//	cligen.Extensions(paging.Extension())
//
// It knows one style of paging: an input argument with the fields offset and
// limit, and an answer { rows, page { total } }.
package paging

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
	"github.com/vektah/gqlparser/v2/ast"
)

//go:embed paging.tmpl
var files embed.FS

// Paged is the annotation; make one with All.
type Paged struct {
	// Size is how many rows --all asks for at a time.
	Size int
	// Arg is the argument with offset and limit; the extension finds it.
	Arg *cligen.Arg
	// Default is what the server takes when Arg is left out, as JSON; the
	// extension finds it.
	Default string
}

// AnnotationName is "Paged".
func (Paged) AnnotationName() string { return "Paged" }

// All adds --all, which asks for size rows at a time: the most the server
// gives in one page.
func All(size int) Paged { return Paged{Size: size} }

type extension struct{ cligen.DefaultExtension }

// Extension is the paging extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("paging").ParseFS(files, "paging.tmpl"))}
}

func (extension) Hooks() []cligen.Hook { return []cligen.Hook{cligen.Edit(find)} }

// number reports a field that can hold a whole number: an Int, or a scalar of
// the schema's own.
func number(schema *ast.Schema, f *ast.FieldDefinition) bool {
	return f != nil && f.Type.Elem == nil && schema.Types[f.Type.Name()].Kind == ast.Scalar && !slices.Contains([]string{"String", "ID", "Boolean"}, f.Type.Name())
}

// find finds the argument with offset and limit of every paged operation, and
// refuses one that answers no page.
func find(g *cligen.Graph) error {
	for _, op := range g.Operations {
		for _, a := range op.Args {
			if a.Annotations["Paged"] != nil {
				return fmt.Errorf("paging: the annotation stands on the argument %s of %s: annotate the operation", a.Name, op.Name)
			}
		}
		p, ok := op.Annotations["Paged"].(Paged)
		if !ok {
			continue
		}
		for _, a := range op.Args {
			arg := op.Def.Arguments.ForName(a.Name)
			fields := g.Schema.Types[arg.Type.Name()].Fields
			if arg.Type.Elem != nil || !number(g.Schema, fields.ForName("offset")) || !number(g.Schema, fields.ForName("limit")) {
				continue
			}
			if p.Arg != nil {
				return fmt.Errorf("paging: %s has two input arguments with offset and limit, %s and %s: which of them turns the pages cannot be told", op.Name, p.Arg.Name, a.Name)
			}
			p.Arg = a
			if arg.DefaultValue != nil {
				value, err := arg.DefaultValue.Value(nil)
				if err != nil {
					return err
				}
				text, err := json.Marshal(value)
				if err != nil {
					return err
				}
				p.Default = string(text)
			}
		}
		if p.Arg == nil {
			return fmt.Errorf("paging: %s has no input argument with the numbers offset and limit", op.Name)
		}
		if p.Size < 1 {
			return fmt.Errorf("paging: %s: All(%d) asks for no rows", op.Name, p.Size)
		}
		answer := g.Schema.Types[op.Def.Type.Name()].Fields
		rows, page := answer.ForName("rows"), answer.ForName("page")
		if op.Def.Type.Elem != nil || rows == nil || rows.Type.Elem == nil || page == nil || page.Type.Elem != nil || !number(g.Schema, g.Schema.Types[page.Type.Name()].Fields.ForName("total")) {
			return fmt.Errorf("paging: %s answers %s, which is no page { rows page { total } } with a list and a number", op.Name, op.Def.Type)
		}
		op.Annotate(p)
	}
	return nil
}
