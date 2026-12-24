package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// relayCur is the cursor field of a Relay edge, selected beside the node
// when the edge type has one.
const relayCur = "cursor"

// matchArg finds an argument that takes one value by one of the names,
// directly or as the last part of a flattened input field
// ("pagination.limit"). One the app fills counts: m.Fill before m.Page gives
// what m.Page before m.Fill does.
func matchArg(args []*commandspec.Arg, names []string) string {
	for _, n := range names {
		for _, a := range args {
			if a.Kind == commandspec.ArgObject {
				continue
			}
			if a.Name == n || strings.HasSuffix(a.Name, "."+n) {
				return a.Name
			}
		}
	}
	return ""
}

// shapeOf recognises one paging style by the names in List.Paging; nil
// when the field does not have that whole shape. One argument name alone
// (limit, first, offset) never makes a shape: every style needs its
// arguments and the matching answer (pageInfo, a next cursor, a list).
func (g *generator) shapeOf(style string, cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	if def == nil {
		return nil
	}
	switch style {
	case commandspec.PagingRelay:
		return g.relayShape(cmd, f, def)
	case commandspec.PagingCursor:
		return g.cursorShape(cmd, f, def)
	case commandspec.PagingOffset:
		return g.offsetShape(cmd, f, def)
	}
	return nil
}

// shapeNeeds says what a style needs, for errors.
func (g *generator) shapeNeeds(style string) string {
	p := g.list.Paging
	switch style {
	case commandspec.PagingRelay:
		return fmt.Sprintf("arguments %s and %s, an answer with %s { %s %s } and a list in %s", p.Relay.First, p.Relay.After, p.Relay.PageInfo, p.Relay.HasNext, p.Relay.End, strings.Join(p.Relay.Items, " or "))
	case commandspec.PagingCursor:
		return fmt.Sprintf("arguments %s and %s, an answer object with a list and a %s field", strings.Join(p.Cursor.Limit, "/"), strings.Join(p.Cursor.Cursor, "/"), strings.Join(p.Cursor.Next, "/"))
	case commandspec.PagingOffset:
		return fmt.Sprintf("arguments %s and %s and a list answer", strings.Join(p.Offset.Limit, "/"), strings.Join(p.Offset.Offset, "/"))
	}
	return "a shape it can recognise"
}

func (g *generator) relayShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	r := g.list.Paging.Relay
	if f.Type.Elem != nil || def.Kind != ast.Object {
		return nil
	}
	pi := def.Fields.ForName(r.PageInfo)
	if pi == nil {
		return nil
	}
	pid := g.schema.Types[pi.Type.Name()]
	if pid == nil || pid.Fields.ForName(r.HasNext) == nil || pid.Fields.ForName(r.End) == nil {
		return nil
	}
	first, after := matchArg(cmd.Args, []string{r.First}), matchArg(cmd.Args, []string{r.After})
	if first == "" || after == "" {
		return nil
	}
	// The connection's own fields (totalCount) go beside the items and
	// pageInfo, as on a connection that is not paged.
	pageInfoSel := strings.TrimSpace(r.PageInfo + " { " + r.HasNext + " " + r.End + " } " + g.otherLeaves(def, r.PageInfo))
	for _, it := range r.Items {
		spec := commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: first, Cursor: after,
			HasNext: "." + r.PageInfo + "." + r.HasNext, Next: "." + r.PageInfo + "." + r.End,
		}
		if sh := g.relayItems(def, it, spec, pageInfoSel); sh != nil {
			return sh
		}
	}
	return nil
}

// relayItems is the Relay shape whose items sit at one of the
// List.Paging.Relay.Items paths ("nodes", "edges.node") of def; nil when
// def has no list of objects there.
func (g *generator) relayItems(def *ast.Definition, itemsPath string, spec commandspec.PagingSpec, pageInfoSel string) *shape {
	parts := strings.Split(itemsPath, ".")
	lf := def.Fields.ForName(parts[0])
	if lf == nil || lf.Type.Elem == nil {
		return nil
	}
	ld := g.schema.Types[lf.Type.Name()]
	if ld == nil {
		return nil
	}
	sh := &shape{list: true, paging: &spec}
	switch {
	case len(parts) == 1 && isComposite(ld):
		sh.itemType = ld
		spec.Items = "." + parts[0]
		sh.wrap = func(s string) string { return parts[0] + " { " + s + " } " + pageInfoSel }
	case len(parts) == 2:
		nf := ld.Fields.ForName(parts[1])
		if nf == nil {
			return nil
		}
		nd := g.schema.Types[nf.Type.Name()]
		if nd == nil || !isComposite(nd) {
			return nil
		}
		sh.itemType = nd
		spec.Items = "[." + parts[0] + "[]." + parts[1] + "]"
		cursor := ""
		if ld.Fields.ForName(relayCur) != nil {
			cursor = " " + relayCur
		}
		sh.wrap = func(s string) string {
			return parts[0] + " { " + parts[1] + " { " + s + " }" + cursor + " } " + pageInfoSel
		}
	default:
		return nil
	}
	return sh
}

func (g *generator) cursorShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	c := g.list.Paging.Cursor
	if f.Type.Elem != nil || def.Kind != ast.Object {
		return nil
	}
	var next string
	for _, n := range c.Next {
		if fd := def.Fields.ForName(n); fd != nil && fd.Type.Elem == nil {
			if nd := g.schema.Types[fd.Type.Name()]; nd != nil && isComposite(nd) {
				continue // a next object is not a cursor
			}
			next = n
			break
		}
	}
	limit, cursor := matchArg(cmd.Args, c.Limit), matchArg(cmd.Args, c.Cursor)
	if next == "" || limit == "" || cursor == "" {
		return nil
	}
	itemsField, itemDef := g.listField(def, c.Items)
	if itemDef == nil {
		return nil
	}
	return &shape{
		list: true, itemType: itemDef, lists: g.pageLists(def, c.Items),
		paging: &commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: limit, Cursor: cursor, Next: "." + next, Items: "." + itemsField},
		wrap: func(s string) string {
			return strings.TrimSpace(itemsField + " { " + s + " } " + g.otherLeaves(def, itemsField))
		},
	}
}

func (g *generator) offsetShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	o := g.list.Paging.Offset
	limit, offset := matchArg(cmd.Args, o.Limit), matchArg(cmd.Args, o.Offset)
	if limit == "" || offset == "" {
		return nil
	}
	spec := &commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: limit, Offset: offset}
	if f.Type.Elem != nil {
		if !isComposite(def) {
			return nil
		}
		spec.Items = "."
		return &shape{list: true, itemType: def, paging: spec}
	}
	itemsField, itemDef := g.listField(def, o.Items)
	if itemDef == nil {
		return nil
	}
	spec.Items = "." + itemsField
	return &shape{list: true, itemType: itemDef, paging: spec, lists: g.pageLists(def, o.Items), wrap: func(s string) string {
		return strings.TrimSpace(itemsField + " { " + s + " } " + g.otherLeaves(def, itemsField))
	}}
}

// pageLists are the jq paths of the lists of an answer object that may hold a
// page's items: its own lists, of plain values too, and those of its single
// objects. A style's names do not tell them apart, so with more than one the
// items must be named. named is the field List.Paging says holds them.
func (g *generator) pageLists(def *ast.Definition, named string) []string {
	if named != "" {
		return []string{"." + named}
	}
	var out []string
	for _, f := range def.Fields {
		if f.Type.Elem != nil {
			out = append(out, "."+f.Name)
			continue
		}
		if in := g.schema.Types[f.Type.Name()]; in != nil && in.Kind == ast.Object {
			for _, inner := range in.Fields {
				if inner.Type.Elem != nil {
					out = append(out, "."+f.Name+"."+inner.Name)
				}
			}
		}
	}
	return out
}

// namedParts is a style's spec with every part named, as a hook must give
// it to name Items, the list that holds the items.
func namedParts(spec commandspec.PagingSpec, items string) commandspec.PagingSpec {
	spec.Items = items
	return spec
}

// checkPagingParts checks the parts a paging spec names: arguments the
// command has, paths that are jq, and what the style needs to know where
// the pages end.
func checkPagingParts(cmd *commandspec.Command, field string, spec *commandspec.PagingSpec) error {
	for _, n := range []string{spec.Limit, spec.Cursor, spec.Offset, spec.Page} {
		if n != "" && slices.IndexFunc(cmd.Args, func(a *commandspec.Arg) bool { return a.Name == n && a.Kind != commandspec.ArgObject }) < 0 {
			return fmt.Errorf("Page %s: %s", field, cmd.NoArg(n))
		}
	}
	for _, p := range []string{spec.Next, spec.HasNext, spec.TotalPages, spec.Items} {
		if p != "" && !strings.HasPrefix(p, ".") && !strings.HasPrefix(p, "[") {
			return fmt.Errorf("Page %s: %q is not a jq path (it starts with . or [)%s", field, p, commandspec.FieldHint(p))
		}
	}
	switch spec.Style {
	case commandspec.PagingCursor, commandspec.PagingRelay:
		if spec.Cursor == "" || spec.Next == "" {
			return fmt.Errorf("Page %s: style %s needs Cursor and Next", field, spec.Style)
		}
	case commandspec.PagingOffset:
		if spec.Offset == "" || spec.Limit == "" {
			return fmt.Errorf("Page %s: style offset needs Offset and Limit (a short page ends it)", field)
		}
	case commandspec.PagingPage:
		if spec.Page == "" {
			return fmt.Errorf("Page %s: style page needs Page (the argument that takes the page number)", field)
		}
		if spec.HasNext == "" && spec.TotalPages == "" && spec.Limit == "" {
			return fmt.Errorf("Page %s: style page needs HasNext, TotalPages or Limit (a short page ends it) to know where the pages end", field)
		}
	}
	return nil
}

// overrideShape applies a paging spec that names its parts.
func (g *generator) overrideShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition, sh shape, given commandspec.PagingSpec) (shape, error) {
	spec := &given
	if spec.Items == "" {
		spec.Items = "."
	}
	if err := checkPagingParts(cmd, f.Name, spec); err != nil {
		return sh, err
	}
	sh.paging = spec
	sh.list = true
	sh.otherRows = spec.Items != "." || f.Type.Elem == nil || f.Type.Elem.Elem != nil
	// A simple ".field" items path names the item type, for columns; the
	// item selection then goes inside that field, beside the page's other
	// scalars (the next cursor, the page count), as the detected styles do.
	if def != nil && strings.Count(spec.Items, ".") == 1 && len(spec.Items) > 1 && !strings.ContainsAny(spec.Items[1:], "[]| ") {
		field := spec.Items[1:]
		if lf := def.Fields.ForName(field); lf != nil {
			if ld := g.schema.Types[lf.Type.Name()]; ld != nil && isComposite(ld) {
				sh.itemType, sh.otherRows = ld, lf.Type.Elem == nil || lf.Type.Elem.Elem != nil
				var paths []string
				for _, p := range []string{spec.Next, spec.HasNext, spec.TotalPages} {
					if !g.coveredByLeaves(def, p) {
						paths = append(paths, p)
					}
				}
				nested := g.nestedPaths(def, paths...)
				sh.wrap = func(s string) string {
					return strings.TrimSpace(field + " { " + s + " } " + g.otherLeaves(def, field) + nested)
				}
				return sh, nil
			}
		}
	}
	if path, item := g.itemsPath(f, spec.Items); path != nil {
		sh = g.followItems(sh, def, path, item)
	}
	return sh, nil
}

// nestedPaths selects the object fields that simple ".a.b" jq paths read
// (pageInfo { hasNextPage endCursor }), so a named relay override, or a
// page count kept in a nested object, is in the document. Top-level
// scalars are already selected beside the items.
func (g *generator) nestedPaths(def *ast.Definition, paths ...string) string {
	type node struct {
		order []string
		kids  map[string]*node
	}
	root := &node{kids: map[string]*node{}}
	for _, p := range paths {
		parts := strings.Split(strings.TrimPrefix(p, "."), ".")
		if p == "" || len(parts) < 2 || strings.ContainsAny(p, "[]|( ") {
			continue
		}
		at, d := root, def
		for _, part := range parts {
			fd := d.Fields.ForName(part)
			if fd == nil {
				break
			}
			if at.kids[part] == nil {
				at.kids[part] = &node{kids: map[string]*node{}}
				at.order = append(at.order, part)
			}
			at = at.kids[part]
			if nd := g.schema.Types[fd.Type.Name()]; nd != nil && isComposite(nd) {
				d = nd
			}
		}
	}
	var write func(n *node) string
	write = func(n *node) string {
		var b strings.Builder
		for _, k := range n.order {
			b.WriteString(" " + k)
			if kid := n.kids[k]; len(kid.order) > 0 {
				b.WriteString(" {" + write(kid) + " }")
			}
		}
		return b.String()
	}
	var b strings.Builder
	for _, k := range root.order {
		if kid := root.kids[k]; len(kid.order) > 0 {
			b.WriteString(" " + k + " {" + write(kid) + " }")
		}
	}
	return b.String()
}

// listField finds the list-of-objects field of a page type: the named one,
// else the first.
func (g *generator) listField(def *ast.Definition, name string) (string, *ast.Definition) {
	for _, fd := range def.Fields {
		if name != "" && fd.Name != name {
			continue
		}
		if fd.Type.Elem == nil {
			continue
		}
		if ld := g.schema.Types[fd.Type.Name()]; ld != nil && isComposite(ld) {
			return fd.Name, ld
		}
	}
	return "", nil
}

// otherLeaves is what a page type holds beside the items list (and the
// other fields skip names): its scalar fields, and each single object
// field (a page { total } or pageInfo) with its own scalar fields, so a
// count or total the API puts in a nested object is in the answer, not
// only in --select.
func (g *generator) otherLeaves(def *ast.Definition, skip ...string) string {
	var out []string
	for _, fd := range g.selectable(def) {
		if slices.Contains(skip, fd.Name) {
			continue
		}
		d := g.schema.Types[fd.Type.Name()]
		if d == nil || !isComposite(d) {
			out = append(out, fd.Name)
			continue
		}
		if fd.Type.Elem == nil && d.Kind == ast.Object {
			if inner := g.leaves(d, map[string]string{}); inner != "" {
				out = append(out, fd.Name+" { "+inner+" }")
			}
		}
	}
	return strings.Join(out, " ")
}

// coveredByLeaves reports whether otherLeaves already selects a ".a.b"
// path: a single object field of def and one of its scalars.
func (g *generator) coveredByLeaves(def *ast.Definition, path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "."), ".")
	if len(parts) != 2 {
		return false
	}
	fd := def.Fields.ForName(parts[0])
	if fd == nil || fd.Type.Elem != nil {
		return false
	}
	d := g.schema.Types[fd.Type.Name()]
	if d == nil || d.Kind != ast.Object || !slices.Contains(g.selectable(def), fd) {
		return false
	}
	inner := d.Fields.ForName(parts[1])
	if inner == nil || !slices.Contains(g.selectable(d), inner) {
		return false
	}
	id := g.schema.Types[inner.Type.Name()]
	return id == nil || !isComposite(id)
}
