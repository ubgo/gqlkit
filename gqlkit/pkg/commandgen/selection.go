package commandgen

import (
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// selectDepth is how many object levels a default selection goes down.
const selectDepth = 2

// typenameField names an object's concrete type; selected on interfaces and
// unions so the output says which member each item is.
const typenameField = "__typename"

// defaultSelection builds the default selection of a type: every scalar and
// enum field, plus object fields down to selectDepth levels. A type
// already on the path is skipped (cycle guard), fields that need an argument
// and fields FilterFields drops are left out, and unions select
// __typename plus each member's leaves.
//
// A type with none of these (every field needs an argument, or holds only
// objects too deep or already on the path) is asked for its __typename: a
// document must ask for something, and one such operation must not stop
// the others. noteEmpty says so in the summary.
func (g *generator) defaultSelection(def *ast.Definition) string {
	if sel := g.selectionOf(def, 0, map[string]bool{def.Name: true}); sel != "" {
		return sel
	}
	return typenameField
}

// noteEmpty notes each command that asks for nothing but the __typename of
// an object, as no field of it can be asked for by default.
func (g *generator) noteEmpty() {
	for _, c := range g.list.Commands {
		sh, ok := g.shapes[c]
		if !ok || sh.itemType == nil || sh.itemType.Kind != ast.Object || c.SelectPlaceholder != typenameField || g.selects[c] != "" {
			continue
		}
		g.notes = append(g.notes, fmt.Sprintf("command %s: %s %s asks only for __typename: each field of %s needs an argument, is deprecated or left out by FilterFields, or holds no plain field within %d levels; choose fields in a hook with m.Select", c.Name, c.Kind, c.Field, sh.itemType.Name, selectDepth))
	}
}

func (g *generator) selectionOf(def *ast.Definition, level int, onPath map[string]bool) string {
	if def.Kind == ast.Union {
		parts := []string{typenameField}
		taken := map[string]string{}
		for _, m := range def.Types {
			md := g.schema.Types[m]
			if md == nil {
				continue
			}
			if inner := g.leaves(md, taken); inner != "" {
				parts = append(parts, "... on "+m+" { "+inner+" }")
			}
		}
		return strings.Join(parts, " ")
	}
	return g.fieldsOf(def, level, onPath, "")
}

// fieldsOf is selectionOf for an object or an interface, without the field
// called skip.
func (g *generator) fieldsOf(def *ast.Definition, level int, onPath map[string]bool, skip string) string {
	var parts []string
	if def.Kind == ast.Interface {
		parts = append(parts, typenameField)
	}
	for _, f := range g.selectable(def) {
		if f.Name == skip {
			continue
		}
		fd := g.schema.Types[f.Type.Name()]
		if fd == nil || !isComposite(fd) {
			parts = append(parts, f.Name)
			continue
		}
		if level+1 > selectDepth || onPath[fd.Name] {
			continue
		}
		onPath[fd.Name] = true
		inner := g.selectionOf(fd, level+1, onPath)
		delete(onPath, fd.Name)
		if inner != "" {
			parts = append(parts, f.Name+" { "+inner+" }")
		}
	}
	return strings.Join(parts, " ")
}

// leaves is a union member's scalar and enum fields. taken holds the type
// of every name the members before it answer: GraphQL refuses a document
// that asks for one name with two types (String and String! are two), so
// such a field is asked for as <Member>_<field>.
func (g *generator) leaves(def *ast.Definition, taken map[string]string) string {
	var out []string
	for _, f := range g.selectable(def) {
		if fd := g.schema.Types[f.Type.Name()]; fd != nil && isComposite(fd) {
			continue
		}
		key, typ := f.Name, f.Type.String()
		if t, ok := taken[key]; ok && t != typ {
			for key = def.Name + "_" + f.Name; taken[key] != "" || def.Fields.ForName(key) != nil; {
				key += "_"
			}
		}
		taken[key] = typ
		if key != f.Name {
			out = append(out, key+": "+f.Name)
			continue
		}
		out = append(out, f.Name)
	}
	return strings.Join(out, " ")
}

// selectable is the fields a default selection may name: no introspection
// fields, none that need an argument, none FilterFields drops, and none
// deprecated (the schema says to stop reading them; --select can
// still ask for one).
func (g *generator) selectable(d *ast.Definition) []*ast.FieldDefinition {
	var out []*ast.FieldDefinition
	for _, f := range d.Fields {
		if strings.HasPrefix(f.Name, "__") || deprecation(f.Directives) != nil || !g.keepField(d, f) {
			continue
		}
		needsArg := false
		for _, a := range f.Arguments {
			if a.Type.NonNull && a.DefaultValue == nil {
				needsArg = true
			}
		}
		if !needsArg {
			out = append(out, f)
		}
	}
	return out
}

// keepField applies FilterFields.
func (g *generator) keepField(d *ast.Definition, f *ast.FieldDefinition) bool {
	for _, keep := range g.opts.fieldFilter {
		if !keep(d, f) {
			return false
		}
	}
	return true
}

func isComposite(d *ast.Definition) bool {
	return d.Kind == ast.Object || d.Kind == ast.Interface || d.Kind == ast.Union
}

// deprecation is a field's @deprecated directive, or nil.
func deprecation(dirs ast.DirectiveList) *ast.Directive {
	return dirs.ForName("deprecated")
}

// deprecationReason is the reason @deprecated gives (its default when it
// names none).
func deprecationReason(d *ast.Directive) string {
	if a := d.Arguments.ForName("reason"); a != nil && a.Value != nil && a.Value.Raw != "" {
		return a.Value.Raw
	}
	return "No longer supported"
}
