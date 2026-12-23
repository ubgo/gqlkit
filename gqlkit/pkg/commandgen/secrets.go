package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// checkSecrets fails for a List.Secrets entry the schema does not have: a
// misspelt one would mask nothing, and nobody would notice.
func (g *generator) checkSecrets() error {
	var errs []error
	for _, key := range g.list.Secrets.Fields {
		typ, name, _ := strings.Cut(key, ".")
		def := g.schema.Types[typ]
		if def == nil || def.Fields.ForName(name) == nil || def.Kind == ast.InputObject {
			errs = append(errs, fmt.Errorf("Secrets.Fields: the schema has no output field %q (Type.field)", key))
			continue
		}
		when, ok := g.list.Secrets.When[key]
		if !ok {
			continue
		}
		if f := def.Fields.ForName(when); f == nil || f.Type.Name() != "Boolean" || f.Type.Elem != nil {
			errs = append(errs, fmt.Errorf("Secrets.When[%q]: %s has no Boolean field %q", key, typ, when))
		}
	}
	if len(errs) == 0 {
		g.list.Secrets.AlwaysMask = g.alwaysMask()
	}
	return errors.Join(errs...)
}

// alwaysMask is List.Secrets.AlwaysMask: a hand-written selection is masked
// by field name (the runner has no schema), so a condition of A.value that
// B.value does not have is safe only while B has no field of the
// condition's name.
func (g *generator) alwaysMask() []string {
	sec := g.list.Secrets
	var out []string
	for conditional, when := range sec.When {
		_, name, _ := strings.Cut(conditional, ".")
		for _, key := range sec.Fields {
			typ, other, _ := strings.Cut(key, ".")
			if other == name && sec.When[key] != when && g.schema.Types[typ].Fields.ForName(when) != nil {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// secretKey is the List.Secrets.Fields entry that makes a field secret, or
// "". A field read through an interface is the same value as the field of
// the object behind it, so naming either makes both secret.
func (g *generator) secretKey(def *ast.Definition, field string) string {
	types := append([]string{def.Name}, def.Interfaces...)
	if def.Kind == ast.Interface {
		for _, t := range g.schema.GetPossibleTypes(def) {
			types = append(types, t.Name)
		}
	}
	for _, t := range types {
		if key := t + "." + field; slices.Contains(g.list.Secrets.Fields, key) {
			return key
		}
	}
	return ""
}

// findSecrets sets the secret fields of a command: the paths of the ones
// its document selects, with their conditions, and the ones --select could
// ask for.
func (g *generator) findSecrets(c *commandspec.Command, op *ast.OperationDefinition) {
	root, ok := op.SelectionSet[0].(*ast.Field)
	if !ok {
		return
	}
	when := map[string]string{}
	def := g.schema.Query
	if op.Operation == ast.Mutation {
		def = g.schema.Mutation
	}
	g.secretPaths(def, ast.SelectionSet{root}, "", c, when)
	if len(when) > 0 {
		c.SecretWhen = when
	}
	if c.SelectPlaceholder != "" {
		c.SelectSecrets = g.reachableSecrets(root.Definition.Type.Name())
	}
}

// secretPaths adds the secret fields of a selection to the command. Paths
// start at the root field's value, so the root field itself is "."; path is
// "" for the operation's own selection.
func (g *generator) secretPaths(def *ast.Definition, set ast.SelectionSet, path string, c *commandspec.Command, when map[string]string) {
	for _, s := range set {
		switch v := s.(type) {
		case *ast.InlineFragment:
			if inner := g.schema.Types[v.TypeCondition]; inner != nil {
				g.secretPaths(inner, v.SelectionSet, path, c, when)
			}
		case *ast.Field:
			fd := def.Fields.ForName(v.Name)
			if fd == nil {
				continue
			}
			p := strings.TrimSuffix(path, ".") + "." + v.Alias
			if path == "" {
				p = "."
			}
			if fd.Type.Elem != nil {
				p += "[]"
			}
			if key := g.secretKey(def, v.Name); key != "" {
				w := g.list.Secrets.When[key]
				switch {
				case !slices.Contains(c.SecretPaths, p):
					c.SecretPaths = append(c.SecretPaths, p)
					if w != "" {
						when[p] = w
					}
				case when[p] != w:
					// Two members of a union answer one path under different
					// conditions: masked always, since the path cannot tell them.
					delete(when, p)
				}
			}
			if inner := g.schema.Types[fd.Type.Name()]; inner != nil && len(v.SelectionSet) > 0 {
				g.secretPaths(inner, v.SelectionSet, p, c, when)
			}
		}
	}
}

// reachableSecrets are the secret fields a selection that starts at a type
// can name, through any number of objects, sorted.
func (g *generator) reachableSecrets(typeName string) []string {
	var out []string
	seen := map[string]bool{}
	todo := []string{typeName}
	for len(todo) > 0 {
		def := g.schema.Types[todo[0]]
		todo = todo[1:]
		if def == nil || !isComposite(def) || seen[def.Name] {
			continue
		}
		seen[def.Name] = true
		for _, t := range g.schema.GetPossibleTypes(def) {
			todo = append(todo, t.Name)
		}
		for _, f := range def.Fields {
			if key := g.secretKey(def, f.Name); key != "" {
				out = append(out, key)
			}
			todo = append(todo, f.Type.Name())
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
