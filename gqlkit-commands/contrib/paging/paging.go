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
	"fmt"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
	"github.com/vektah/gqlparser/v2"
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

// asksForPage reports whether the query of an operation asks for the rows and
// the total. A query the schema does not allow is for the server to refuse.
func asksForPage(schema *ast.Schema, op *cligen.Operation) bool {
	doc, err := gqlparser.LoadQueryWithRules(schema, op.Query, nil)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(doc.Operations, func(o *ast.OperationDefinition) bool {
		return asks(o.SelectionSet, op.Name, "rows") && asks(o.SelectionSet, op.Name, "page", "total")
	})
}

// asks reports whether the answer to a selection has a path of names.
func asks(set ast.SelectionSet, path ...string) bool {
	return len(path) == 0 || slices.ContainsFunc(set, func(s ast.Selection) bool {
		switch s := s.(type) {
		case *ast.Field:
			return s.Alias == path[0] && asks(s.SelectionSet, path[1:]...)
		case *ast.InlineFragment:
			return asks(s.SelectionSet, path...)
		case *ast.FragmentSpread:
			return asks(s.Definition.SelectionSet, path...)
		}
		return false
	})
}

// find finds the argument with offset and limit of every paged operation, and
// refuses one that answers no page, or does not ask for it.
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
		if !asksForPage(g.Schema, op) {
			return fmt.Errorf("paging: the query of %s does not ask for rows and page { total }, which --all reads: ask for them in a hook, as with Select(\"rows { id } page { total }\")", op.Name)
		}
		op.Annotate(p)
	}
	return nil
}
