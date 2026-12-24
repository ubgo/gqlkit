package commandgen

import (
	"errors"
	"fmt"
	"maps"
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
		g.list.Secrets.AlwaysMask, g.list.Secrets.Types = g.alwaysMask(), g.secretTypes()
	}
	return errors.Join(errs...)
}

// alwaysMask is List.Secrets.AlwaysMask: a hand-written selection (api graphql) is
// masked by field name, so a condition of A.value that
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

// secretKeys are the List.Secrets.Fields entries that make a field secret. A
// field read through an interface is the same value as the field of the
// object behind it, so naming either makes both secret. An object's own
// entry speaks for it alone.
func (g *generator) secretKeys(def *ast.Definition, field string) []string {
	var types []string
	add := func(d *ast.Definition) { types = append(append(types, d.Name), d.Interfaces...) }
	add(def)
	if def.Kind == ast.Interface {
		for _, t := range g.schema.GetPossibleTypes(def) {
			add(t)
		}
	} else if own := def.Name + "." + field; slices.Contains(g.list.Secrets.Fields, own) {
		return []string{own}
	}
	var keys []string
	for _, t := range types {
		if key := t + "." + field; slices.Contains(g.list.Secrets.Fields, key) && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// secretTypes is List.Secrets.Types for the whole schema: the fields named
// like a secret one, and those that lead on to one.
func (g *generator) secretTypes() map[string]map[string]commandspec.SecretField {
	if len(g.list.Secrets.Fields) == 0 {
		return nil
	}
	named := func(field string) bool {
		return slices.ContainsFunc(g.list.Secrets.Fields, func(key string) bool {
			_, name, _ := strings.Cut(key, ".")
			return strings.EqualFold(name, field)
		})
	}
	out := map[string]map[string]commandspec.SecretField{}
	put := func(def *ast.Definition, name string, f commandspec.SecretField) {
		if out[def.Name] == nil {
			out[def.Name] = map[string]commandspec.SecretField{}
		}
		out[def.Name][name] = f
	}
	for _, def := range g.schema.Types {
		if !isComposite(def) || def.BuiltIn {
			continue
		}
		for _, f := range def.Fields {
			if !named(f.Name) {
				continue
			}
			sf := commandspec.SecretField{By: g.secretKeys(def, f.Name)}
			if len(sf.By) > 0 {
				sf.Type = f.Type.String()
			}
			put(def, f.Name, sf)
		}
	}
	// leads reports whether a selection of a type can ask for a field in out.
	leads := func(typ string) bool {
		def := g.schema.Types[typ]
		return out[typ] != nil || def != nil && slices.ContainsFunc(g.schema.GetPossibleTypes(def), func(t *ast.Definition) bool { return out[t.Name] != nil })
	}
	for grown := true; grown; {
		grown = false
		for _, def := range g.schema.Types {
			if !isComposite(def) || def.BuiltIn {
				continue
			}
			for _, f := range def.Fields {
				if sf := out[def.Name][f.Name]; sf.Type == "" && leads(f.Type.Name()) {
					sf.Type = f.Type.String()
					put(def, f.Name, sf)
					grown = true
				}
			}
		}
	}
	return out
}

// keepSecretTypes leaves in List.Secrets.Types what the runner reads: the
// types --select can reach, and every secret field.
func (g *generator) keepSecretTypes() {
	reached := map[string]bool{}
	for _, c := range g.list.Commands {
		if c.SelectPlaceholder != "" && c.Document != "" {
			g.reach(commandspec.NamedType(c.Returns), true, reached)
		}
	}
	for typ, fields := range g.list.Secrets.Types {
		if reached[typ] {
			continue
		}
		maps.DeleteFunc(fields, func(name string, f commandspec.SecretField) bool {
			return !slices.Contains(f.By, typ+"."+name)
		})
		if len(fields) == 0 {
			delete(g.list.Secrets.Types, typ)
		}
	}
}

// findSecrets sets the secret fields of a command: the paths of the ones
// its document selects, with their conditions, and the ones --select could
// ask for.
func (g *generator) findSecrets(c *commandspec.Command, op *ast.OperationDefinition, frags ast.FragmentDefinitionList) {
	root, ok := op.SelectionSet[0].(*ast.Field)
	if !ok {
		return
	}
	def := g.schema.Query
	if op.Operation == ast.Mutation {
		def = g.schema.Mutation
	}
	path := "."
	if root.Definition.Type.Elem != nil {
		path = ".[]"
	}
	paths, when := commandspec.SecretFieldsAsked(g.list, root.Definition.Type.Name(), path, root.SelectionSet, frags)
	if secret, w := commandspec.SecretBy(g.list, g.secretKeys(def, root.Name)); secret {
		paths = append([]string{path}, paths...)
		if w != "" {
			when[path] = w
		}
	}
	c.SecretPaths = paths
	if len(when) > 0 {
		c.SecretWhen = when
	}
	if c.SelectPlaceholder != "" {
		c.SelectSecrets = g.reachableSecrets(root.Definition.Type.Name())
	}
}

// reach adds the types a selection that starts at a type can ask fields of,
// through any number of objects; interfaces: with those of each object, which
// a fragment may name.
func (g *generator) reach(typeName string, interfaces bool, seen map[string]bool) {
	todo := []string{typeName}
	for len(todo) > 0 {
		def := g.schema.Types[todo[0]]
		todo = todo[1:]
		if def == nil || !isComposite(def) || seen[def.Name] {
			continue
		}
		seen[def.Name] = true
		if interfaces {
			todo = append(todo, def.Interfaces...)
		}
		for _, t := range g.schema.GetPossibleTypes(def) {
			todo = append(todo, t.Name)
		}
		for _, f := range def.Fields {
			todo = append(todo, f.Type.Name())
		}
	}
}

// reachableSecrets are the secret fields a selection that starts at a type
// can name, sorted.
func (g *generator) reachableSecrets(typeName string) []string {
	seen := map[string]bool{}
	g.reach(typeName, false, seen)
	var out []string
	for typ := range seen {
		for _, f := range g.list.Secrets.Types[typ] {
			out = append(out, f.By...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
