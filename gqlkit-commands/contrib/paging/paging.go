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

func (extension) Hooks() []cligen.Hook { return []cligen.Hook{cligen.Edit(find)} }

// find finds the argument with offset and limit of every paged operation.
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
			if arg.Type.Elem != nil || fields.ForName("offset") == nil || fields.ForName("limit") == nil {
				continue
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
			return fmt.Errorf("paging: %s has no input argument with offset and limit", op.Name)
		}
		op.Annotate(p)
	}
	return nil
}
