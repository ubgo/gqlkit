package commandgen

import (
	"cmp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// ask writes a command's document: its arguments as variables, and the
// selection a hook gave or the default one. A paged command's selection is of
// one item, with the fields the paging reads around it.
func (g *generator) ask(c *commandspec.Command) {
	op := g.ops[c]
	item := op.Field.Type
	if c.Paging != nil {
		item, _ = g.itemsAt(item, c.Paging.Items) // checkPaging told a fault
	}
	c.Selection = ""
	if d := g.schema.Types[item.Name()]; d != nil && isComposite(d) {
		c.Selection = cmp.Or(g.selects[c], g.defaultSelection(d))
	}
	whole := c.Selection
	if c.Paging != nil && c.Paging.Items != "" {
		whole = g.around(c, op.Field.Type)
	}
	c.List = c.Paging != nil || op.Field.Type.Elem != nil
	c.Document = g.document(op, whole)
	g.written[c] = c.Document
}

// around is a paged command's whole selection: the items, what the paging
// reads, and the page's other plain fields and objects of them.
func (g *generator) around(c *commandspec.Command, answer *ast.Type) string {
	p := c.Paging
	keep := []string{}
	for _, part := range pageFields(p) {
		if part.name != "" {
			keep = append(keep, part.name)
		}
	}
	items := strings.Split(p.Items, ".")
	var level func(t *ast.Type, at int, prefix string) string
	level = func(t *ast.Type, at int, prefix string) string {
		var parts []string
		d := g.schema.Types[t.Name()]
		selectable := map[string]bool{}
		for _, f := range g.selectable(d) {
			selectable[f.Name] = true
		}
		for _, f := range d.Fields {
			path := prefix + f.Name
			inner := ""
			switch {
			case at < len(items) && f.Name == items[at] && at == len(items)-1:
				inner = c.Selection
			case at < len(items) && f.Name == items[at]:
				inner = level(f.Type, at+1, path+".")
			case leadsTo(keep, path):
				if g.isObject(f.Type) {
					inner = g.pageObject(f.Type, keep, path)
				}
			case !selectable[f.Name] || at > 0 || f.Type.Elem != nil && g.isObject(f.Type):
				continue
			case g.isObject(f.Type):
				if inner = g.pageObject(f.Type, nil, path); inner == "" {
					continue
				}
			}
			if inner != "" {
				inner = " { " + inner + " }"
			}
			parts = append(parts, f.Name+inner)
		}
		return strings.Join(parts, " ")
	}
	return level(answer, 0, "")
}

// unprinted are the fields of a page that FilterFields drops and the paging
// reads all the same: they are asked for, and are no part of what is printed. An
// object with nothing else in it is one of them.
func (g *generator) unprinted(c *commandspec.Command) []string {
	root := g.rootOf(c)
	if root == nil || c.Paging == nil || c.Paging.Items == "" { // checkOutput tells a selection that does not fit
		return nil
	}
	var walk func(set ast.SelectionSet, prefix string) (paths []string, all bool)
	walk = func(set ast.SelectionSet, prefix string) (paths []string, all bool) {
		all = true
		eachField(set, func(f *ast.Field, _ ast.SelectionSet) {
			path := prefix + f.Alias
			inner, whole := []string{path}, true
			switch {
			case path == c.Paging.Items:
				inner, whole = nil, false
			case leadsTo([]string{c.Paging.Items}, path) || g.keepField(f.ObjectDefinition, f.Definition):
				if whole = false; len(f.SelectionSet) == 0 {
					inner = nil
				} else if below, all := walk(f.SelectionSet, path+"."); all {
					whole = true
				} else {
					inner = below
				}
			}
			paths, all = append(paths, inner...), all && whole
		})
		return paths, all
	}
	paths, _ := walk(root.SelectionSet, "")
	return paths
}

// leadsTo is whether path is one of paths, or leads to one.
func leadsTo(paths []string, path string) bool {
	for _, p := range paths {
		if p == path || strings.HasPrefix(p, path+".") {
			return true
		}
	}
	return false
}

// pageObject selects the plain fields of an object of a page, and the ones
// the paging reads below it.
func (g *generator) pageObject(t *ast.Type, keep []string, path string) string {
	d := g.schema.Types[t.Name()]
	plain := map[string]bool{}
	for _, f := range g.selectable(d) {
		plain[f.Name] = !g.isObject(f.Type)
	}
	var parts []string
	for _, f := range d.Fields {
		at := path + "." + f.Name
		switch kept := leadsTo(keep, at); {
		case kept && g.isObject(f.Type):
			parts = append(parts, f.Name+" { "+g.pageObject(f.Type, keep, at)+" }")
		case kept, plain[f.Name]:
			parts = append(parts, f.Name)
		}
	}
	return strings.Join(parts, " ")
}

// document writes the request: one variable per argument, the call and the
// selection. Only a non-null variable carries the schema's default, since it
// could not be left out else; the server applies the others.
func (g *generator) document(op *Operation, sel string) string {
	f := op.Field
	var vars, call []string
	for _, a := range f.Arguments {
		if g.argDropped(op, a) {
			continue
		}
		v := "$" + a.Name + ": " + a.Type.String()
		if a.DefaultValue != nil && a.Type.NonNull {
			v += " = " + a.DefaultValue.String()
		}
		vars = append(vars, v)
		call = append(call, a.Name+": $"+a.Name)
	}
	doc := op.Kind
	if len(vars) > 0 {
		doc += "(" + strings.Join(vars, ", ") + ")"
	}
	doc += " { " + f.Name
	if len(call) > 0 {
		doc += "(" + strings.Join(call, ", ") + ")"
	}
	if sel != "" {
		doc += " { " + sel + " }"
	}
	return doc + " }"
}

// listLike reports whether an answer reads as a list, for names and the
// summary: a list, or an object with exactly one list of objects beside
// something that pages it (a number, a cursor, pageInfo).
func (g *generator) listLike(f *ast.FieldDefinition) bool {
	if f.Type.Elem != nil {
		return true
	}
	return g.rowsOf(f.Type) != ""
}

// rowsOf is the one list of objects of a page-shaped answer, or "".
func (g *generator) rowsOf(t *ast.Type) string {
	d := g.schema.Types[t.Name()]
	if d == nil || d.Kind != ast.Object || t.Elem != nil {
		return ""
	}
	lists, pages := []string{}, false
	for _, f := range d.Fields {
		switch {
		case f.Type.Elem != nil && g.isObject(f.Type):
			lists = append(lists, f.Name)
		case pageWord(f.Name):
			pages = true
		}
	}
	switch {
	case !pages || len(lists) == 0:
		return ""
	case len(lists) == 1:
		return lists[0]
	case strings.Contains(" "+strings.Join(lists, " ")+" ", " nodes "):
		return "nodes" // a connection with both nodes and edges
	}
	return ""
}

// pageWord is whether a field's name is one of a page's own facts.
func pageWord(name string) bool {
	switch strings.ToLower(name) {
	case "pageinfo", "page", "pagination", "total", "totalcount", "totalpages", "count", "next", "nextcursor", "nexttoken", "cursor", "hasmore", "hasnext", "hasnextpage", "limit", "offset":
		return true
	}
	return false
}
