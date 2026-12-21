package commandgen

import (
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// selectDepth is how many object levels a default selection goes down.
const selectDepth = 2

// typenameField names an object's concrete type; selected on interfaces and
// unions so the output says which member each item is.
const typenameField = "__typename"

// selection is a generated selection set and the jq paths of the secret
// fields it holds.
type selection struct {
	text        string
	secretPaths []string
}

// defaultSelection builds the default selection of a type: every scalar and
// enum field, plus object fields down to selectDepth levels. A type
// already on the path is skipped (cycle guard), fields that need an argument
// and fields FilterFields drops are left out, and unions select
// __typename plus each member's leaves. base is the jq path of the value.
func (g *generator) defaultSelection(def *ast.Definition, base string) selection {
	var sel selection
	sel.text = g.selectionOf(def, 0, map[string]bool{def.Name: true}, base, &sel.secretPaths)
	return sel
}

func (g *generator) selectionOf(def *ast.Definition, level int, onPath map[string]bool, path string, secrets *[]string) string {
	if def.Kind == ast.Union {
		parts := []string{typenameField}
		for _, m := range def.Types {
			md := g.schema.Types[m]
			if md == nil {
				continue
			}
			if inner := g.leaves(md, path, secrets); inner != "" {
				parts = append(parts, "... on "+m+" { "+inner+" }")
			}
		}
		return strings.Join(parts, " ")
	}
	var parts []string
	if def.Kind == ast.Interface {
		parts = append(parts, typenameField)
	}
	for _, f := range g.selectable(def) {
		fd := g.schema.Types[f.Type.Name()]
		fpath := path + "." + f.Name
		if f.Type.Elem != nil {
			fpath += "[]"
		}
		if fd == nil || !isComposite(fd) {
			parts = append(parts, f.Name)
			g.noteSecret(def.Name, f.Name, fpath, secrets)
			continue
		}
		if level+1 > selectDepth || onPath[fd.Name] {
			continue
		}
		onPath[fd.Name] = true
		inner := g.selectionOf(fd, level+1, onPath, fpath, secrets)
		delete(onPath, fd.Name)
		if inner != "" {
			parts = append(parts, f.Name+" { "+inner+" }")
		}
	}
	return strings.Join(parts, " ")
}

// leaves is a type's scalar and enum fields only.
func (g *generator) leaves(def *ast.Definition, path string, secrets *[]string) string {
	var out []string
	for _, f := range g.selectable(def) {
		if fd := g.schema.Types[f.Type.Name()]; fd != nil && isComposite(fd) {
			continue
		}
		out = append(out, f.Name)
		p := path + "." + f.Name
		if f.Type.Elem != nil {
			p += "[]"
		}
		g.noteSecret(def.Name, f.Name, p, secrets)
	}
	return strings.Join(out, " ")
}

func (g *generator) noteSecret(typeName, field, path string, secrets *[]string) {
	if slices.Contains(g.list.Secrets.Fields, typeName+"."+field) && !slices.Contains(*secrets, path) {
		*secrets = append(*secrets, path)
	}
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

// secretPathsOf walks a command's selection to find the secret fields in
// it (List.Secrets.Fields).
func (g *generator) secretPathsOf(def *ast.Definition, set ast.SelectionSet, path string, out *[]string, when map[string]string) {
	for _, s := range set {
		switch v := s.(type) {
		case *ast.Field:
			fd := def.Fields.ForName(v.Name)
			if fd == nil {
				continue
			}
			p := path + "." + v.Alias
			if fd.Type.Elem != nil {
				p += "[]"
			}
			g.noteSecret(def.Name, v.Name, p, out)
			if w, ok := g.list.Secrets.When[def.Name+"."+v.Name]; ok && slices.Contains(*out, p) {
				when[p] = w
			}
			if inner := g.schema.Types[fd.Type.Name()]; inner != nil && len(v.SelectionSet) > 0 {
				g.secretPathsOf(inner, v.SelectionSet, p, out, when)
			}
		case *ast.InlineFragment:
			if inner := g.schema.Types[v.TypeCondition]; inner != nil {
				g.secretPathsOf(inner, v.SelectionSet, path, out, when)
			}
		}
	}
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
