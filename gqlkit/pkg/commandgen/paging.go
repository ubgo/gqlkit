package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// relayEdges and relayNode are the parts of an "edges.node" items path.
const (
	relayEdges = "edges"
	relayNode  = "node"
	relayCur   = "cursor"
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

// matchArg finds a flag-taking argument by one of the names, directly or as
// the last part of a flattened input field ("pagination.limit").
func matchArg(args []*commandspec.Arg, names []string) string {
	for _, n := range names {
		for _, a := range args {
			if a.Kind == commandspec.ArgObject || a.Source != nil {
				continue
			}
			if a.Name == n || strings.HasSuffix(a.Name, "."+n) {
				return a.Name
			}
		}
	}
	return ""
}

// detectShape works out paging and the item type of a root field.
func (g *generator) detectShape(cmd *commandspec.Command, f *ast.FieldDefinition) (shape, error) {
	def := g.schema.Types[f.Type.Name()]
	var sh shape
	if def != nil && isComposite(def) {
		sh.itemType = def
	}
	sh.list = f.Type.Elem != nil

	var override *commandspec.PagingOverride
	if cc := g.cfg.Commands.Fields[f.Name]; cc != nil {
		override = cc.Paging
	}
	if override != nil && override.Off {
		return sh, nil
	}
	if override != nil && override.Style != "" {
		return g.overrideShape(cmd, f, def, sh, override)
	}
	if def == nil || cmd.Kind != commandspec.KindQuery {
		return sh, nil
	}
	for _, style := range g.cfg.Paging.Styles {
		var got *shape
		switch style {
		case commandspec.PagingRelay:
			got = g.relayShape(cmd, f, def)
		case commandspec.PagingCursor:
			got = g.cursorShape(cmd, f, def)
		case commandspec.PagingOffset:
			got = g.offsetShape(cmd, f, def)
		}
		if got != nil {
			return *got, nil
		}
	}
	return sh, nil
}

func (g *generator) relayShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	r := g.cfg.Paging.Relay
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
	pageInfoSel := r.PageInfo + " { " + r.HasNext + " " + r.End + " }"
	for _, it := range r.Items {
		parts := strings.Split(it, ".")
		lf := def.Fields.ForName(parts[0])
		if lf == nil || lf.Type.Elem == nil {
			continue
		}
		ld := g.schema.Types[lf.Type.Name()]
		if ld == nil {
			continue
		}
		sh := &shape{list: true, paging: &commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: first, Cursor: after,
			HasNext: "." + r.PageInfo + "." + r.HasNext, Next: "." + r.PageInfo + "." + r.End,
		}}
		switch {
		case len(parts) == 1 && isComposite(ld):
			sh.itemType = ld
			sh.paging.Items = "." + parts[0]
			sh.wrap = func(s string) string { return parts[0] + " { " + s + " } " + pageInfoSel }
		case len(parts) == 2:
			nf := ld.Fields.ForName(parts[1])
			if nf == nil {
				continue
			}
			nd := g.schema.Types[nf.Type.Name()]
			if nd == nil || !isComposite(nd) {
				continue
			}
			sh.itemType = nd
			sh.paging.Items = "[." + parts[0] + "[]." + parts[1] + "]"
			cursor := ""
			if ld.Fields.ForName(relayCur) != nil {
				cursor = " " + relayCur
			}
			sh.wrap = func(s string) string {
				return parts[0] + " { " + parts[1] + " { " + s + " }" + cursor + " } " + pageInfoSel
			}
		default:
			continue
		}
		return sh
	}
	return nil
}

func (g *generator) cursorShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	c := g.cfg.Paging.Cursor
	if f.Type.Elem != nil || def.Kind != ast.Object {
		return nil
	}
	var next string
	for _, n := range c.Next {
		if fd := def.Fields.ForName(n); fd != nil && fd.Type.Elem == nil {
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
		list: true, itemType: itemDef,
		paging: &commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: limit, Cursor: cursor, Next: "." + next, Items: "." + itemsField},
		wrap: func(s string) string {
			return strings.TrimSpace(itemsField + " { " + s + " } " + g.otherLeaves(def, itemsField))
		},
	}
}

func (g *generator) offsetShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition) *shape {
	o := g.cfg.Paging.Offset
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
	return &shape{list: true, itemType: itemDef, paging: spec, wrap: func(s string) string {
		return strings.TrimSpace(itemsField + " { " + s + " } " + g.otherLeaves(def, itemsField))
	}}
}

// overrideShape applies commands.<field>.paging.
func (g *generator) overrideShape(cmd *commandspec.Command, f *ast.FieldDefinition, def *ast.Definition, sh shape, o *commandspec.PagingOverride) (shape, error) {
	spec := &commandspec.PagingSpec{Style: o.Style, Limit: o.Limit, Cursor: o.Cursor, Offset: o.Offset, Next: o.Next, Items: o.Items, Max: o.Max}
	if spec.Items == "" {
		spec.Items = "."
	}
	for _, n := range []string{spec.Limit, spec.Cursor, spec.Offset} {
		if n != "" && slices.IndexFunc(cmd.Args, func(a *commandspec.Arg) bool { return a.Name == n }) < 0 {
			return sh, fmt.Errorf("commands.%s.paging: %q is not an argument", f.Name, n)
		}
	}
	switch o.Style {
	case commandspec.PagingCursor, commandspec.PagingRelay:
		if spec.Cursor == "" || spec.Next == "" {
			return sh, fmt.Errorf("commands.%s.paging: style %s needs cursor and next", f.Name, o.Style)
		}
	case commandspec.PagingOffset:
		if spec.Offset == "" {
			return sh, fmt.Errorf("commands.%s.paging: style offset needs offset", f.Name)
		}
	}
	sh.paging = spec
	sh.list = true
	// A simple ".field" items path names the item type, for columns; the
	// item selection then goes inside that field, beside the page's other
	// scalars (the next cursor), as the detected styles do.
	if def != nil && strings.Count(spec.Items, ".") == 1 && len(spec.Items) > 1 {
		field := spec.Items[1:]
		if lf := def.Fields.ForName(field); lf != nil {
			if ld := g.schema.Types[lf.Type.Name()]; ld != nil && isComposite(ld) {
				sh.itemType = ld
				sh.wrap = func(s string) string {
					return strings.TrimSpace(field + " { " + s + " } " + g.otherLeaves(def, field))
				}
			}
		}
	}
	return sh, nil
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

// otherLeaves is a page type's scalar fields beside the items list.
func (g *generator) otherLeaves(def *ast.Definition, skip string) string {
	var out []string
	for _, fd := range g.selectable(def) {
		if fd.Name == skip {
			continue
		}
		if d := g.schema.Types[fd.Type.Name()]; d != nil && isComposite(d) {
			continue
		}
		out = append(out, fd.Name)
	}
	return strings.Join(out, " ")
}
