package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The items of a page whose Items is more than one field name: any jq that
// hands out objects of the answer as they are ([.edges[].node],
// .edges | map(.node), .data.rows, [.rows[] | select(.live)]).

// itemsPath is where the items of root field f sit, as field names from its
// answer ("edges", "node"), and their type; nil where the jq makes values of
// its own, or nothing says where they come from.
func (g *generator) itemsPath(f *ast.FieldDefinition, items string) ([]string, *ast.Definition) {
	if t := g.pageGrid(f, items); t != nil && t != f.Type {
		if item := g.schema.Types[t.Name()]; item != nil && item.Kind == ast.Object {
			return fieldNames(items), item // the objects in the rows' lists
		}
	}
	out, why := jqshape.Misses(items, g.namedValue(".", f.Type, nil), false)
	if why != "" || out.Elem == nil {
		return nil, nil
	}
	path := fieldNames(out.Elem.Name)
	item := g.schema.Types[out.Elem.Type]
	if out.Elem.Kind != kindObject || len(path) == 0 || item == nil {
		return nil, nil
	}
	def := g.schema.Types[f.Type.Name()]
	for _, name := range path {
		if def == nil {
			return nil, nil
		}
		fd := def.Fields.ForName(name)
		if fd == nil {
			return nil, nil // a field of one of an interface's types
		}
		def = g.schema.Types[fd.Type.Name()]
	}
	return path, item
}

// fieldNames are the field names of a value's name in messages:
// ".edges[].node" is edges, node.
func fieldNames(name string) []string {
	return strings.FieldsFunc(strings.ReplaceAll(name, "[]", ""), func(r rune) bool { return r == '.' })
}

// followItems puts the item selection of a shape at path, first at each
// level (--select replaces the first text that matches), beside everything
// else the page's default selection asks for.
func (g *generator) followItems(sh shape, page *ast.Definition, path []string, item *ast.Definition) shape {
	onPath := map[string]bool{page.Name: true}
	var before, after string
	def := page
	for level, name := range path {
		before += name + " { "
		rest := " }"
		if others := g.fieldsOf(def, level, onPath, name); others != "" {
			rest += " " + others
		}
		after = rest + after
		def = g.schema.Types[def.Fields.ForName(name).Type.Name()]
		onPath[def.Name] = true
	}
	sh.itemType = item
	sh.itemSel = g.selectionOf(item, len(path), onPath)
	sh.wrap = func(sel string) string {
		if item.Fields.ForName(path[0]) == nil && asksFor(sel, path) {
			return sel // the whole page's selection, not one item's
		}
		return before + sel + after
	}
	return sh
}

// asksFor reports whether a selection asks for the fields of a path, each
// under the one before.
func asksFor(sel string, path []string) bool {
	q, err := parser.ParseQuery(&ast.Source{Input: "{ " + sel + " }"})
	if err != nil || len(q.Operations) != 1 {
		return false
	}
	set := q.Operations[0].SelectionSet
	for _, name := range path {
		fields := fieldsUnder(set)[name]
		if len(fields) == 0 {
			return false
		}
		set = nil
		for _, f := range fields {
			set = append(set, f.SelectionSet...)
		}
	}
	return true
}

// keepForPaging sets Paging.Keep: what the paging of a command reads below
// the place --select replaces. A selection without it would answer null
// there: rows filtered away, or no more pages, without a word.
func (g *generator) keepForPaging(c *commandspec.Command) {
	p := c.Paging
	if p == nil {
		return
	}
	p.Keep = nil
	if c.SelectPlaceholder == "" {
		return
	}
	at, ok := selectionPlace(c)
	answer := g.answer(c)
	if !ok || answer == nil {
		return
	}
	var keep []string
	for _, part := range pagingPaths(p) {
		for _, read := range jqshape.Fields(part.text, answer) {
			names := fieldNames(read)
			if len(names) > len(at) && slices.Equal(names[:len(at)], at) {
				keep = append(keep, strings.Join(names[len(at):], "."))
			}
		}
	}
	slices.Sort(keep)
	keep = slices.Compact(keep)
	for _, k := range keep {
		// "data" goes without saying beside "data.rows".
		if !slices.ContainsFunc(keep, func(x string) bool { return strings.HasPrefix(x, k+".") }) {
			p.Keep = append(p.Keep, k)
		}
	}
}

// placeField stands for the item selection while its place is looked for.
const placeField = "gqlkit_selection"

// selectionPlace is where --select's text goes in a command's document: the
// response keys that lead there from the root field's answer.
func selectionPlace(c *commandspec.Command) ([]string, bool) {
	doc := strings.Replace(c.Document, c.SelectionText(), "{ "+placeField+" }", 1)
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil || len(q.Operations) != 1 {
		return nil, false
	}
	var find func(set ast.SelectionSet, at []string) ([]string, bool)
	find = func(set ast.SelectionSet, at []string) ([]string, bool) {
		for key, fields := range fieldsUnder(set) {
			for _, f := range fields {
				if f.Name == placeField {
					return at, true
				}
				if found, ok := find(f.SelectionSet, append(slices.Clone(at), key)); ok {
					return found, true
				}
			}
		}
		return nil, false
	}
	at, ok := find(q.Operations[0].SelectionSet, nil)
	if !ok || len(at) == 0 {
		return nil, false
	}
	return at[1:], true
}
