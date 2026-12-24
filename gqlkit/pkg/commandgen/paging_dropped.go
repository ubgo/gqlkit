package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
	"github.com/vektah/gqlparser/v2/ast"
)

// What the paging of a command reads and FilterFields drops: paging needs
// it, so the document asks for it all the same, and a note says so.

// pagingRead is one field of the answer that the paging of a command reads.
type pagingRead struct {
	// part is the setting that reads it ("Paging.Next").
	part string
	// path are the field names that lead to it.
	path []string
	// dropped are the fields on the way that FilterFields drops, as
	// Type.field.
	dropped []string
	// object is set where the field holds objects: whoever reads it says
	// what it asks of them.
	object bool
}

// droppedReads are the fields the paging p reads in the answer of
// root field f, of which FilterFields drops one, or an object on the way
// to one.
func (g *generator) droppedReads(f *ast.FieldDefinition, p *commandspec.PagingSpec) []pagingRead {
	if p == nil || len(g.opts.fieldFilter) == 0 {
		return nil
	}
	var out []pagingRead
	full := g.namedValue(".", f.Type, nil)
	for _, part := range pagingPaths(p) {
		for _, name := range jqshape.Fields(part.text, full) {
			read := pagingRead{part: part.name, path: fieldNames(name)}
			def := g.schema.Types[f.Type.Name()]
			for _, field := range read.path {
				var fd *ast.FieldDefinition
				if def != nil {
					fd = def.Fields.ForName(field)
				}
				if fd == nil {
					def, read.dropped = nil, nil // a field of one of an interface's types
					break
				}
				if !g.keepField(def, fd) {
					read.dropped = append(read.dropped, def.Name+"."+fd.Name)
				}
				def = g.schema.Types[fd.Type.Name()]
			}
			read.object = def != nil && isComposite(def)
			if len(read.dropped) > 0 {
				out = append(out, read)
			}
		}
	}
	return out
}

// askDropped is the selection sel of a paged answer with what its paging
// reads and FilterFields dropped.
func (g *generator) askDropped(f *ast.FieldDefinition, p *commandspec.PagingSpec, sel string) string {
	for _, read := range g.droppedReads(f, p) {
		if !read.object && !asksFor(sel, read.path) {
			sel += " " + strings.Join(read.path, " { ") + strings.Repeat(" }", len(read.path)-1)
		}
	}
	return sel
}

// noteDropped notes each field that FilterFields drops and the document of
// a paged command asks for: its author meant to hide it, and it prints.
func (g *generator) noteDropped(c *commandspec.Command) {
	op := g.ops[c]
	if op == nil {
		return
	}
	var said []string
	for _, read := range g.droppedReads(op.Field, c.Paging) {
		for _, field := range read.dropped {
			if slices.Contains(said, field) {
				continue
			}
			said = append(said, field)
			g.notes = append(g.notes, fmt.Sprintf("command %s: FilterFields drops %s, but %s reads it, so the document asks for it and the answer prints it", c.Name, field, read.part))
		}
	}
}
