package commandgen

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// shape is what a root field's answer looks like for output and paging:
// where the items are, their type, and the selection to send.
type shape struct {
	paging   *commandspec.PagingSpec
	itemType *ast.Definition // nil when the answer is not a list of objects
	// itemSel is the default selection of an item; "" is that of itemType.
	itemSel string
	list    bool
	// lists are the lists of the answer that a paging style alone may take
	// for the items (pageLists); more than one, and it cannot tell.
	lists []string
	// args are the arguments a paging style alone fills, by part, with
	// those it cannot choose between (styleArg).
	args map[string]styleArg
	// otherRows: the rows are not known to be itemType's objects (plain
	// values, lists, items at a path the generator does not follow), so its
	// fields make no columns: the runner reads them off the rows.
	otherRows bool
	// followed: otherRows by a path the generator does follow, to itemType's
	// objects (followItems).
	followed bool
	// grid is the type of the page's list where its rows are lists.
	grid *ast.Type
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
	sh.otherRows = sh.list && f.Type.Elem.Elem != nil // [[Todo]]: a row is a list
	return sh
}

// applyShape sets a command's document, item selection, list flag, paging
// and default columns from a shape. sel is the item selection ("" for the
// generated default).
func (g *generator) applyShape(cmd *commandspec.Command, sh shape, sel string) {
	if sh.paging != nil {
		if sh.grid = g.pageGrid(g.ops[cmd].Field, sh.paging.Items); sh.grid != nil {
			sh.otherRows = true
		}
	}
	g.shapes[cmd] = sh
	itemSel := cmp.Or(sel, sh.itemSel)
	if itemSel == "" && sh.itemType != nil {
		itemSel = g.defaultSelection(sh.itemType)
	}
	fullSel := ""
	if sh.wrap != nil {
		fullSel = g.askDropped(g.ops[cmd].Field, sh.paging, sh.wrap(itemSel))
	} else {
		itemSel = g.askDropped(g.ops[cmd].Field, sh.paging, itemSel)
		fullSel = itemSel
		if sel != "" && !sh.list {
			fullSel = g.connectionSelection(cmd, sh.itemType, itemSel)
		}
	}
	cmd.SelectPlaceholder = itemSel
	cmd.Document = g.document(cmd.Kind, g.ops[cmd], fullSel)
	cmd.List = sh.list
	cmd.Paging = sh.paging
	if sh.list && sh.itemType != nil && (cmd.Output == nil || (len(cmd.Output.Columns) == 0 && cmd.Output.From == "") || g.defaultColumnsKept(cmd)) {
		if cmd.Output == nil {
			cmd.Output = &commandspec.CommandOutput{}
		}
		cmd.Output.Columns = g.defaultColumns(sh, sel)
		if len(cmd.Output.Columns) == 0 {
			cmd.Output.Columns = nil
		}
		g.columns[cmd] = slices.Clone(cmd.Output.Columns)
	}
	dropEmptyOutput(cmd)
}

// pageGrid is the type of the list a page of root field f keeps at items (the
// answer itself, or at a path of fields) where its rows are lists, else nil.
func (g *generator) pageGrid(f *ast.FieldDefinition, items string) *ast.Type {
	t, def := f.Type, g.schema.Types[f.Type.Name()]
	for _, name := range strings.FieldsFunc(items, func(r rune) bool { return r == '.' }) {
		if def == nil || t.Elem != nil {
			return nil
		}
		in := def.Fields.ForName(name)
		if in == nil {
			return nil // jq of another form
		}
		t, def = in.Type, g.schema.Types[in.Type.Name()]
	}
	if t.Elem == nil || t.Elem.Elem == nil {
		return nil
	}
	return t
}

// dropEmptyOutput takes away an Output with nothing set.
func dropEmptyOutput(c *commandspec.Command) {
	if o := c.Output; o != nil && len(o.Columns) == 0 && o.Default == "" && o.FormatFlag == "" && o.Formats == nil && o.From == "" && o.Define == nil {
		c.Output = nil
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

// defaultColumns are a list command's default table columns: those of
// the item selection a hook set with Model.Select (sel), else those of the
// item type. A table then has a column for every scalar field it asks for
// and none for a field it no longer fetches, nor for rows that are not
// objects of that type (shape.otherRows).
func (g *generator) defaultColumns(sh shape, sel string) []commandspec.Column {
	switch {
	case sh.otherRows:
		return nil
	case sel == "":
		return g.scalarColumns(sh.itemType)
	}
	return g.selectionColumns(sh.itemType, sel)
}

// selectionColumns are the columns of an item selection: its top-level
// fields that are neither objects nor lists, under the key they answer as
// (an alias names its column), up to List.Output.Table.MaxColumns.
// Fragments are skipped: their fields are not on every row.
func (g *generator) selectionColumns(item *ast.Definition, sel string) []commandspec.Column {
	q, err := parser.ParseQuery(&ast.Source{Input: "{ " + sel + " }"})
	if err != nil || len(q.Operations) == 0 {
		// The document check reports a selection that does not parse.
		return nil
	}
	var cols []commandspec.Column
	for _, s := range q.Operations[0].SelectionSet {
		f, ok := s.(*ast.Field)
		if !ok || len(f.SelectionSet) > 0 {
			continue
		}
		def := item.Fields.ForName(f.Name)
		if def == nil || def.Type.Elem != nil {
			continue
		}
		if d := g.schema.Types[def.Type.Name()]; d != nil && isComposite(d) {
			continue
		}
		key := f.Name
		if f.Alias != "" {
			key = f.Alias
		}
		cols = append(cols, commandspec.ColumnFromPath(key))
		if len(cols) == g.list.Output.Table.MaxColumns {
			break
		}
	}
	return cols
}

// defaultColumnsKept reports whether a command still has the default
// columns the generator gave it, so a new selection may replace them.
// Columns a hook set stay.
func (g *generator) defaultColumnsKept(c *commandspec.Command) bool {
	def, ok := g.columns[c]
	return ok && c.Output != nil && c.Output.From == "" && sameColumns(def, c.Output.Columns)
}

// sameColumns reports whether b are the generated columns a, untouched.
func sameColumns(a, b []commandspec.Column) bool {
	return slices.EqualFunc(a, b, func(x, y commandspec.Column) bool {
		return x.Title == y.Title && x.Path == y.Path && x.Width == y.Width && y.Func == nil
	})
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

// connectionSelection is what a command that is not paged sends for the
// selection a hook set: where its answer def is a connection, one item's,
// with the connection's other fields around it; the selection itself where
// it is one of the whole answer (its own fields, or the path to the items).
func (g *generator) connectionSelection(cmd *commandspec.Command, def *ast.Definition, sel string) string {
	if !g.isConnection(def) {
		return sel
	}
	from, item := g.connectionItems(def)
	path := fieldNames(strings.Trim(from, "[]"))
	one := g.followItems(shape{}, def, path, item).wrap(sel)
	fits := func(sel string) bool {
		_, errs := gqlparser.LoadQueryWithRules(g.schema, g.document(cmd.Kind, g.ops[cmd], sel), nil)
		return len(errs) == 0
	}
	if fits(sel) && (asksFor(sel, path[:1]) || !fits(one)) {
		return sel
	}
	return one
}

// isConnection reports whether def is a connection-shaped object.
func (g *generator) isConnection(def *ast.Definition) bool {
	if def == nil {
		return false
	}
	_, node := g.connectionItems(def)
	return node != nil
}
