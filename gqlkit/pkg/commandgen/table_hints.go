package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The hints at a table: a line of a hook that gives a command rows, and
// columns where the rows have no plain field of their own.

// hintRows hints at a command whose rows have no plain field to show in a
// table (every field it selects is an object or a list) and that no hook
// gave columns or a row path: the runner prints JSON on a terminal instead
// and refuses -o table. A single object whose every field is an object is
// not one: the runner tables it by key, a row per field. Nor are a union's
// or an interface's rows, nor a command a paging or connection hint is
// about.
func (g *generator) hintRows(op *Operation, c *commandspec.Command, hint hintFunc) {
	sh, ok := g.plainless(op, c)
	if !ok {
		return
	}
	why := op.Name + " answers rows with no plain field, so a terminal prints JSON and -o table is refused; "
	if !sh.list && c.Paging == nil {
		if !slices.ContainsFunc(g.selectable(sh.itemType), func(f *ast.FieldDefinition) bool { return f.Type.Elem != nil }) {
			return
		}
		why = op.Name + " answers one object with no plain field, so a terminal prints JSON and -o table is refused; "
		if how := g.pageRows(op, c); how != "" {
			hint(c, HintTable, why+how)
			return
		}
	}
	how := "give them columns (Output.Columns, a jq path each) or other rows (Output.From) in a hook"
	from, give := "", "give them columns, a jq path each"
	grid := sh.grid
	if c.Paging == nil {
		grid = op.Field.Type
	}
	if grid != nil {
		if from = itemRows("", grid); from != "" {
			give = "make every item a row, with columns, a jq path each"
		}
	}
	if line, ok := g.tableLine(c, from, g.plainPaths(c, sh.itemType, nil)); ok {
		how = give + ", in a hook: " + line
	}
	if !sh.list && c.Paging == nil {
		how = strings.Replace(how, "them", "it", 1)
	}
	hint(c, HintTable, why+how)
}

// plainless is the shape of a command whose rows have no plain field and no
// columns or row path of a hook's; ok is false for every other command.
func (g *generator) plainless(op *Operation, c *commandspec.Command) (sh shape, ok bool) {
	sh, ok = g.shapes[c]
	// A union's or an interface's rows have each type's fields; a paging
	// or connection hint already names what gives the rows.
	if !ok || sh.itemType == nil || sh.itemType.Kind != ast.Object || c.SelectPlaceholder == "" {
		return sh, false
	}
	if c.Paging == nil && (op.Paging != "" || g.isConnection(sh.itemType)) {
		return sh, false
	}
	if c.Paging != nil && sh.otherRows {
		if !sh.followed && sh.grid == nil {
			return sh, false // the rows' type is not known here
		}
		sh.otherRows = sh.grid != nil
	}
	if o := c.Output; o != nil && (len(o.Columns) > 0 || o.From != "") {
		return sh, false
	}
	table := false
	for _, name := range commandspec.FormatNames(g.list, c) {
		if f, ok := commandspec.FormatDef(g.list, c, name); ok && f.Kind == commandspec.FormatTable {
			table = true
		}
	}
	return sh, table && len(g.defaultColumns(sh, g.selects[c])) == 0
}

// pageRows is what to do about a page: an object that holds its items in a
// list. It gives the line that makes the items the rows, or names the lists
// where none stands out; "" is an object whose lists, if any, are not its
// items (the errors of a change).
func (g *generator) pageRows(op *Operation, c *commandspec.Command) string {
	lists := g.pageLists(g.schema.Types[op.Field.Type.Name()], "")
	if !slices.ContainsFunc(lists, func(l string) bool { return !sideList(op.Name, l) }) {
		return ""
	}
	among := strings.Join(lists, ", ")
	from, said := g.likelyItems(op.Field, lists), ""
	if len(lists) > 1 {
		said = fmt.Sprintf("it has more than one list (%s), and %s looks like the items; if it is, ", among, from)
	} else if from == "" {
		from = lists[0]
	}
	if from != "" {
		if line, ok := g.itemsLine(op, c, from); ok {
			return said + "table its items in a hook: " + line
		}
	}
	unasked := slices.DeleteFunc(slices.Clone(lists), func(l string) bool { return asksFor(c.SelectPlaceholder, fieldNames(l)) })
	selects := ""
	if len(unasked) > 0 {
		selects = "; the command does not select " + strings.Join(unasked, ", ") + ": Model.Select does"
	}
	return fmt.Sprintf("in a hook, make the one of its lists (%s) that holds the items its rows (Output.From), with columns (Output.Columns, a jq path each) where they have no plain field%s", among, selects)
}

// itemsLine is the line of a hook that makes the items at from, a list of
// op's answer (likelyItems), the rows: every item one, with a column where
// it has no plain field. ok is false where generation would refuse it.
func (g *generator) itemsLine(op *Operation, c *commandspec.Command, from string) (line string, ok bool) {
	path := fieldNames(strings.Trim(from, "[]"))
	if len(path) == 0 {
		return "", false
	}
	def, t := g.schema.Types[op.Field.Type.Name()], (*ast.Type)(nil)
	for _, name := range path {
		f := def.Fields.ForName(name)
		if f == nil {
			return "", false
		}
		def, t = g.schema.Types[f.Type.Name()], f.Type
	}
	if deep := itemRows(from, t); deep != "" {
		from = deep
	}
	columns := g.plainPaths(c, def, path)
	if def == nil || def.Kind != ast.Object || slices.ContainsFunc(columns, func(path string) bool {
		f := def.Fields.ForName(path[1:])
		return f != nil && f.Type.Elem == nil
	}) {
		columns = []string{""}
	}
	return g.tableLine(c, from, columns)
}

// plainPaths are the jq paths of the plain fields a command selects of its
// rows, which are at path in its answer, from a row; lists of plain values
// come last.
func (g *generator) plainPaths(c *commandspec.Command, row *ast.Definition, path []string) []string {
	q, err := parser.ParseQuery(&ast.Source{Input: c.SelectionText()})
	if err != nil || len(q.Operations) == 0 {
		return nil
	}
	set := q.Operations[0].SelectionSet
	for _, name := range path {
		var inner ast.SelectionSet
		for _, f := range fieldsUnder(set)[name] {
			inner = append(inner, f.SelectionSet...)
		}
		set = inner
	}
	var paths, lists []string
	var walk func(prefix string, def *ast.Definition, set ast.SelectionSet)
	walk = func(prefix string, def *ast.Definition, set ast.SelectionSet) {
		for _, s := range set {
			f, isField := s.(*ast.Field)
			if !isField {
				continue
			}
			var of *ast.FieldDefinition
			if def != nil {
				of = def.Fields.ForName(f.Name)
			}
			at := prefix + "." + f.Alias
			switch {
			case len(f.SelectionSet) > 0:
				var inner *ast.Definition
				if of != nil {
					inner = g.schema.Types[of.Type.Name()]
				}
				walk(at, inner, f.SelectionSet)
			case of != nil && of.Type.Elem != nil:
				lists = append(lists, at)
			default:
				paths = append(paths, at)
			}
		}
	}
	walk("", row, set)
	return append(paths, lists...)
}

// tableLine is the line of a hook that makes the values at from the rows of
// a command ("" is the rows it has), with the first of the columns that
// generation takes ("" is no column: the rows have their own). ok is false
// where it takes none.
func (g *generator) tableLine(c *commandspec.Command, from string, columns []string) (line string, ok bool) {
	for _, path := range columns {
		var names, values, fields []string
		add := func(name, value string) {
			names, values, fields = append(names, "c.Output."+name), append(values, value), append(fields, name+": "+value)
		}
		if from != "" {
			add("From", fmt.Sprintf("%q", from))
		}
		if path != "" {
			add("Columns", fmt.Sprintf("commandspec.Columns(%q)", path))
		}
		line = "c.Output = &commandspec.CommandOutput{" + strings.Join(fields, ", ") + "}"
		if c.Output != nil {
			line = strings.Join(names, ", ") + " = " + strings.Join(values, ", ")
		}
		if g.refuses(c, func(x *commandspec.Command) {
			if x.Output == nil {
				x.Output = &commandspec.CommandOutput{}
			}
			x.Output.From = from
			if path != "" {
				x.Output.Columns = commandspec.Columns(path)
			}
		}) == "" {
			return line, true
		}
	}
	return "", false
}

// itemRows is the Output.From that makes every item of a list of lists a
// row, "" for any other value: its rows are lists, which no column path
// reads. The value is at the jq path at ("" is the answer), of type t; a
// list in it that may be null is passed over.
func itemRows(at string, t *ast.Type) string {
	if t.Elem == nil || t.Elem.Elem == nil {
		return ""
	}
	from := at + "[]"
	if at == "" {
		from = ".[]"
	} else if !t.NonNull {
		from = at + " | values | .[]"
	}
	for t = t.Elem; t.Elem != nil; t = t.Elem {
		if t.NonNull {
			from += "[]"
		} else {
			from += " | values | .[]"
		}
	}
	return "[" + from + "]"
}
