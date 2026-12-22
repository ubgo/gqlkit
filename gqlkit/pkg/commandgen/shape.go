package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// shape is what a root field's answer looks like for output and paging:
// where the items are, their type, and the selection to send.
type shape struct {
	paging   *commandspec.PagingSpec
	itemType *ast.Definition // nil when the answer is not a list of objects
	list     bool
	// wrap builds the full selection around the item selection; nil means
	// the item selection is the whole selection.
	wrap func(itemSel string) string
}

// plainShape is the shape of an unpaged answer: its item type and whether
// it is a list.
func (g *generator) plainShape(f *ast.FieldDefinition) shape {
	var sh shape
	if def := g.schema.Types[f.Type.Name()]; def != nil && isComposite(def) {
		sh.itemType = def
	}
	sh.list = f.Type.Elem != nil
	return sh
}

// applyShape sets a command's document, item selection, list flag, paging
// and default columns from a shape. sel is the item selection ("" for the
// generated default).
func (g *generator) applyShape(cmd *commandspec.Command, sh shape, sel string) {
	g.shapes[cmd] = sh
	itemSel := sel
	if itemSel == "" && sh.itemType != nil {
		itemSel = g.defaultSelection(sh.itemType)
	}
	fullSel := itemSel
	if sh.wrap != nil {
		fullSel = sh.wrap(itemSel)
	}
	cmd.SelectPlaceholder = itemSel
	cmd.Document = g.document(cmd.Kind, g.ops[cmd], fullSel)
	cmd.List = sh.list
	cmd.Paging = sh.paging
	if sh.list && sh.itemType != nil && (cmd.Output == nil || (len(cmd.Output.Columns) == 0 && cmd.Output.From == "")) {
		if cmd.Output == nil {
			cmd.Output = &commandspec.CommandOutput{}
		}
		cmd.Output.Columns = g.scalarColumns(sh.itemType)
		if len(cmd.Output.Columns) == 0 {
			cmd.Output.Columns = nil
		}
		g.columns[cmd] = slices.Clone(cmd.Output.Columns)
	}
	if o := cmd.Output; o != nil && o.Columns == nil && o.Default == "" && o.FormatFlag == "" && o.Formats == nil && o.From == "" && o.Define == nil {
		cmd.Output = nil
	}
}

// document writes the operation: one variable per argument the command
// keeps (with the schema default, so an omitted non-null variable still
// validates), the root field call and the selection.
func (g *generator) document(kind string, op *Operation, sel string) string {
	f := op.Field
	var vars, call []string
	for _, a := range f.Arguments {
		if g.argDropped(op, a) {
			continue
		}
		v := "$" + a.Name + ": " + a.Type.String()
		if a.DefaultValue != nil {
			v += " = " + a.DefaultValue.String()
		}
		vars = append(vars, v)
		call = append(call, a.Name+": $"+a.Name)
	}
	var b strings.Builder
	b.WriteString(kind)
	if len(vars) > 0 {
		b.WriteString("(" + strings.Join(vars, ", ") + ")")
	}
	b.WriteString(" { " + f.Name)
	if len(call) > 0 {
		b.WriteString("(" + strings.Join(call, ", ") + ")")
	}
	if sel != "" {
		b.WriteString(" { " + sel + " }")
	}
	b.WriteString(" }")
	return b.String()
}

// argDropped reports whether FilterArgs drops an argument.
func (g *generator) argDropped(op *Operation, a *ast.ArgumentDefinition) bool {
	for _, keep := range g.opts.argFilters {
		if !keep(op, a) {
			return true
		}
	}
	return false
}

// scalarColumns are the default table columns of an item type: its
// selectable fields that are neither objects nor lists, up to
// List.Output.Table.MaxColumns.
func (g *generator) scalarColumns(item *ast.Definition) []commandspec.Column {
	var cols []commandspec.Column
	for _, f := range g.selectable(item) {
		if d := g.schema.Types[f.Type.Name()]; d != nil && isComposite(d) {
			continue
		}
		if f.Type.Elem != nil {
			continue
		}
		cols = append(cols, commandspec.ColumnFromPath(f.Name))
		if len(cols) == g.list.Output.Table.MaxColumns {
			break
		}
	}
	return cols
}

// connectionItems finds the items of a connection-shaped object by the
// List.Paging.Relay.Items paths ("nodes", "edges.node"): the jq path that lists
// them and their type; nil when def is not a connection.
func (g *generator) connectionItems(def *ast.Definition) (string, *ast.Definition) {
	if def.Kind != ast.Object {
		return "", nil
	}
	for _, it := range g.list.Paging.Relay.Items {
		parts := strings.Split(it, ".")
		lf := def.Fields.ForName(parts[0])
		if lf == nil || lf.Type.Elem == nil {
			continue
		}
		ld := g.schema.Types[lf.Type.Name()]
		if ld == nil {
			continue
		}
		switch len(parts) {
		case 1:
			if isComposite(ld) && ld.Kind == ast.Object {
				return "." + parts[0], ld
			}
		case 2:
			nf := ld.Fields.ForName(parts[1])
			if nf == nil || nf.Type.Elem != nil {
				continue
			}
			if nd := g.schema.Types[nf.Type.Name()]; nd != nil && isComposite(nd) {
				return "[." + parts[0] + "[]." + parts[1] + "]", nd
			}
		}
	}
	return "", nil
}

// isConnection reports whether def is a connection-shaped object.
func (g *generator) isConnection(def *ast.Definition) bool {
	if def == nil {
		return false
	}
	_, node := g.connectionItems(def)
	return node != nil
}
