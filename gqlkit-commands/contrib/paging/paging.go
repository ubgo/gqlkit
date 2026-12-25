// Package paging adds --all to a paged list: the command then reads every
// page and prints one answer with all the rows.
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
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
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

func (extension) Checks() []func(*cligen.Graph) error { return []func(*cligen.Graph) error{find} }

// find finds the argument of every paged operation, and refuses one that is
// not paged in this style: --all would stop after a page, or never.
func find(g *cligen.Graph) error {
	for _, op := range g.Operations {
		p, ok := op.Annotations["Paged"].(Paged)
		if !ok {
			continue
		}
		if p.Size < 1 {
			return fmt.Errorf("paging: %s: a page of %d rows", op.Name, p.Size)
		}
		for _, a := range op.Args {
			for _, def := range g.Schema.Types {
				if (a.Type == def.Name || a.Type == def.Name+"!") && def.Fields.ForName("offset") != nil && def.Fields.ForName("limit") != nil {
					if p.Arg != nil {
						return fmt.Errorf("paging: %s has two arguments with offset and limit, %s and %s", op.Name, p.Arg.Name, a.Name)
					}
					p.Arg = a
				}
			}
		}
		if p.Arg == nil {
			return fmt.Errorf("paging: %s has no input argument with offset and limit", op.Name)
		}
		var err error
		if p.Default, err = p.Arg.LeftOut(); err != nil {
			return err
		}
		if t, err := op.FieldType("rows"); err != nil || t.Elem == nil {
			return fmt.Errorf("paging: the query of %s asks for no list called rows", op.Name)
		}
		if _, err := op.FieldType("page.total"); err != nil {
			return fmt.Errorf("paging: %w", err)
		}
		op.Annotations["Paged"] = p
	}
	return nil
}
