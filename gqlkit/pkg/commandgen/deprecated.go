package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// noteDeprecated tells the fields a default selection leaves out because the API
// marks them deprecated. They still work, and the answer had them before: a
// `--jq .email` of a script gives null from one generation to the next.
func (g *generator) noteDeprecated(c *commandspec.Command) {
	root := g.rootOf(c)
	if root == nil || g.selects[c] != "" || c.Selection == "" {
		return
	}
	items := ""
	if c.Paging != nil {
		items = c.Paging.Items
	}
	var out []string
	// level is the depth below an item, onPath the types above.
	var walk func(set ast.SelectionSet, def *ast.Definition, prefix string, level int, onPath []string)
	walk = func(set ast.SelectionSet, def *ast.Definition, prefix string, level int, onPath []string) {
		path := strings.TrimSuffix(prefix, ".")
		// What stands around the items is asked for in the answer itself only.
		if path == "" || path == items || !leadsTo([]string{items}, path) {
			for _, name := range g.deprecatedOf(def, level < selectDepth, onPath) {
				if !asksPlainly(set, name) {
					out = append(out, prefix+name)
				}
			}
		}
		for _, s := range set {
			switch x := s.(type) {
			case *ast.InlineFragment:
				walk(x.SelectionSet, g.schema.Types[x.TypeCondition], prefix, selectDepth, onPath)
			case *ast.Field:
				if t := x.Definition; t != nil && len(x.SelectionSet) > 0 {
					below, next := prefix+x.Alias, level+1
					if below == items {
						next = 0
					}
					inner := g.schema.Types[t.Type.Name()]
					walk(x.SelectionSet, inner, below+".", next, append(slices.Clone(onPath), inner.Name))
				}
			}
		}
	}
	answer := g.schema.Types[root.Definition.Type.Name()]
	walk(root.SelectionSet, answer, "", 0, []string{answer.Name})
	slices.Sort(out)
	if out = slices.Compact(out); len(out) > 0 {
		g.note(c, "the answer leaves out %s, which the API marks as deprecated; m.Select asks for them", joinAnd(out))
	}
}

// deprecatedOf are the deprecated fields of a type that a default selection
// would name else.
func (g *generator) deprecatedOf(def *ast.Definition, objects bool, onPath []string) []string {
	var out []string
	for _, f := range def.Fields {
		field, only := *f, *def // as if it were not deprecated
		field.Directives, only.Fields = nil, ast.FieldList{&field}
		composite := isComposite(g.schema.Types[f.Type.Name()])
		if deprecation(f.Directives) == nil || composite && (!objects || slices.Contains(onPath, f.Type.Name())) {
			continue
		}
		if len(g.selectable(&only)) > 0 {
			out = append(out, f.Name)
		}
	}
	return out
}
