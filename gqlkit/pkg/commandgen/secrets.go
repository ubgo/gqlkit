package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// checkSecretFields refuses a Secrets entry the schema does not have: a
// misspelt one would mask nothing, and nobody would notice.
func (g *generator) checkSecretFields() error {
	var errs []error
	sec := g.list.Secrets
	for _, key := range sec.Fields {
		typ, name, _ := strings.Cut(key, ".")
		def := g.schema.Types[typ]
		if def == nil || def.Kind == ast.InputObject || def.Fields.ForName(name) == nil {
			errs = append(errs, fmt.Errorf("Secrets.Fields: the schema has no output field %q (Type.field)", key))
		} else if t := def.Fields.ForName(name).Type; g.isObject(t) {
			errs = append(errs, fmt.Errorf("Secrets.Fields: %s is %s, an object; name its secret fields", key, t))
		}
	}
	for _, key := range sortedKeys(sec.When) {
		when := sec.When[key]
		typ, _, _ := strings.Cut(key, ".")
		if !slices.Contains(sec.Fields, key) {
			errs = append(errs, fmt.Errorf("Secrets.When[%q]: Secrets.Fields does not have it", key))
			continue
		}
		if def := g.schema.Types[typ]; def != nil {
			if f := def.Fields.ForName(when); f == nil || f.Type.Elem != nil || f.Type.Name() != "Boolean" {
				errs = append(errs, fmt.Errorf("Secrets.When[%q]: %s has no Boolean field %q", key, typ, when))
			}
		}
	}
	if len(errs) == 0 {
		errs = append(errs, g.checkPublicFields())
	}
	return errors.Join(errs...)
}

// checkPublicFields wants a word about every field that has the name of a
// secret one: a second type with a secret of that name would print it.
func (g *generator) checkPublicFields() error {
	var errs []error
	sec, names, used, open := g.list.Secrets, g.secretNames(), map[string]bool{}, []string{}
	for _, typ := range sortedKeys(g.schema.Types) {
		def := g.schema.Types[typ]
		if def.BuiltIn || def.Kind != ast.Object && def.Kind != ast.Interface {
			continue
		}
		for _, f := range def.Fields {
			key, all := typ+"."+f.Name, "*."+f.Name
			_, named := names[f.Name]
			_, secret := g.secretBy(def, f.Name)
			own, every := slices.Contains(sec.Public, key), slices.Contains(sec.Public, all)
			used[key], used[all] = named, used[all] || named && !secret
			switch {
			case own && secret:
				errs = append(errs, fmt.Errorf("%s is both in Secrets.Public and secret by Secrets.Fields; use one", key))
			case named && !secret && !own && !every && !g.isObject(f.Type):
				open = append(open, key)
			}
		}
	}
	for _, key := range sec.Public {
		if !used[key] {
			errs = append(errs, fmt.Errorf("Secrets.Public: %q is no field with the name of a secret one, so it says nothing (Type.field, or *.field)", key))
		}
	}
	if len(open) > 0 {
		beside := slices.DeleteFunc(slices.Clone(sec.Fields), func(key string) bool {
			_, name, _ := strings.Cut(key, ".")
			return !slices.ContainsFunc(open, func(o string) bool { return strings.HasSuffix(o, "."+name) })
		})
		errs = append(errs, fmt.Errorf("%d field(s) have the name of a secret one (%s), and no hook says whether they are secret too. Keep each in one of these two lists; in Public \"*.name\" stands for all the others of a name:\n%s\n%s",
			len(open), strings.Join(beside, ", "), pasted("Fields", open), pasted("Public", open)))
	}
	return errors.Join(errs...)
}

// pasted is the line that puts fields into a list of Secrets.
func pasted(list string, keys []string) string {
	const most = 4 // on one line
	text := "  m.Secrets." + list + " = append(m.Secrets." + list + ", "
	if len(keys) <= most {
		return text + quotedList(keys) + ")"
	}
	text = strings.TrimSpace(text)
	for some := range slices.Chunk(keys, most) {
		text += "\n    " + quotedList(some) + ","
	}
	return "  " + text + "\n  )"
}

// secretBy is whether a field of a type is secret, and the Boolean field
// beside it that decides, "" for always. A field read through an interface is
// the field of the object behind it, so naming either makes both secret; an
// object's own entry speaks for it alone. Two entries that disagree make it
// always secret.
func (g *generator) secretBy(def *ast.Definition, field string) (when string, secret bool) {
	fields := g.list.Secrets.Fields
	var keys []string
	add := func(types ...string) {
		for _, t := range types {
			if key := t + "." + field; slices.Contains(fields, key) && !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	if def.Kind == ast.Interface {
		add(def.Name)
		add(def.Interfaces...)
		for _, t := range g.schema.GetPossibleTypes(def) {
			add(t.Name)
			add(t.Interfaces...)
		}
	} else if add(def.Name); len(keys) == 0 {
		add(def.Interfaces...)
	}
	for i, key := range keys {
		w := g.list.Secrets.When[key]
		if i > 0 && w != when {
			return "", true
		}
		when = w
	}
	return when, len(keys) > 0
}

// secretPath is one secret field of a document's answer.
type secretPath struct{ path, when string }

// secretPaths are the secret fields of a document, by the names in its
// answer from the root field's value; "" is the root field itself.
func (g *generator) secretPaths(root *ast.Field) []secretPath {
	var out []secretPath
	add := func(path, when string, beside ast.SelectionSet) {
		if when != "" && !asksPlainly(beside, when) {
			when = "" // the field that decides is not in the answer
		}
		if i := slices.IndexFunc(out, func(s secretPath) bool { return s.path == path }); i < 0 {
			out = append(out, secretPath{path, when})
		} else if out[i].when != when {
			out[i].when = "" // two members of a union under one name
		}
	}
	if when, secret := g.secretBy(root.ObjectDefinition, root.Name); secret {
		add("", when, nil)
	}
	var walk func(set ast.SelectionSet, prefix string)
	walk = func(set ast.SelectionSet, prefix string) {
		eachField(set, func(f *ast.Field, beside ast.SelectionSet) {
			path := prefix + f.Alias
			if f.ObjectDefinition != nil {
				if when, secret := g.secretBy(f.ObjectDefinition, f.Name); secret {
					add(path, when, beside)
				}
			}
			walk(f.SelectionSet, path+".")
		})
	}
	walk(root.SelectionSet, "")
	return out
}

// eachField calls do for the fields of a selection, those of its fragments
// too; beside is the set the field stands in.
func eachField(set ast.SelectionSet, do func(f *ast.Field, beside ast.SelectionSet)) {
	for _, s := range set {
		switch x := s.(type) {
		case *ast.Field:
			do(x, set)
		case *ast.InlineFragment:
			eachField(x.SelectionSet, do)
		case *ast.FragmentSpread:
			eachField(x.Definition.SelectionSet, do)
		}
	}
}

// asksPlainly is whether a selection has the field name under its own name.
func asksPlainly(set ast.SelectionSet, name string) bool {
	return slices.ContainsFunc(set, func(s ast.Selection) bool {
		f, ok := s.(*ast.Field)
		return ok && f.Name == name && f.Alias == name
	})
}

// masks is whether a command may print a masked field, by its own selection
// or with --select, so that --show-secrets does something.
func (g *generator) masks(c *commandspec.Command) bool {
	if added(c) || ownRequest(c) || len(g.list.Secrets.Fields) == 0 {
		return false
	}
	// A command made to print its secrets masks them in a table all the same.
	if c.Secrets == commandspec.SecretsShow && !g.hasTable(c) {
		return false
	}
	op := g.ops[c]
	if root := g.rootOf(c); root != nil && len(g.secretPaths(root)) > 0 {
		return true
	}
	return g.takesSelect(c) && g.reachesSecret(op.Field.Type.Name())
}

// reachesSecret is whether a selection that starts at a type can name a
// secret field.
func (g *generator) reachesSecret(typeName string) bool {
	seen := map[string]bool{}
	for todo := []string{typeName}; len(todo) > 0; todo = todo[1:] {
		def := g.schema.Types[todo[0]]
		if def == nil || !isComposite(def) || seen[def.Name] {
			continue
		}
		seen[def.Name] = true
		for _, t := range g.schema.GetPossibleTypes(def) {
			todo = append(todo, t.Name)
		}
		for _, f := range def.Fields {
			if _, secret := g.secretBy(def, f.Name); secret {
				return true
			}
			todo = append(todo, f.Type.Name())
		}
	}
	return false
}

// secretNames are the secret answer fields by name, for a selection written
// by hand: the field that decides, or "" where it is always secret, which it
// is too where types of one field name disagree.
func (g *generator) secretNames() map[string]string {
	out := map[string]string{}
	for _, key := range g.list.Secrets.Fields {
		_, name, _ := strings.Cut(key, ".")
		when := g.list.Secrets.When[key]
		if was, has := out[name]; has && was != when {
			when = ""
		}
		out[name] = when
	}
	return out
}

// secretVars are the secret variables of a command, "input.token", through
// lists.
func (g *generator) secretVars(c *commandspec.Command) []string {
	var out []string
	for _, a := range c.Args {
		if a.Secret {
			out = append(out, a.Name)
		}
		for _, f := range a.SecretFields {
			out = append(out, a.Name+"."+f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// secretsIn are the secret fields inside an argument given as JSON, by the first
// path to each. They are the type's, whichever command marked them, so one below
// a type that holds itself counts too: the library looks for the last name at
// every depth.
func (g *generator) secretsIn(c *commandspec.Command, a *commandspec.Arg) []string {
	if added(c) || plain(a) {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	var walk func(typeName, at string)
	walk = func(typeName, at string) {
		in := g.inputType(typeName)
		if in == nil || seen[typeName] {
			return
		}
		seen[typeName] = true
		for _, f := range in.Fields {
			if g.secretTypes[in.Name+"."+f.Name] {
				out = append(out, at+f.Name)
			}
			walk(f.Type.Name(), at+f.Name+".")
		}
	}
	walk(g.typeOf(c, a).Name(), "")
	slices.Sort(out)
	return out
}

// secretGiven is the first secret field in a value a hook fixed for an
// argument, "" for none, whichever command marked it.
func (g *generator) secretGiven(c *commandspec.Command, a *commandspec.Arg, v any) string {
	if g.secretPlace(c, a) {
		return a.Name
	}
	var find func(typeName, at string, v any) string
	find = func(typeName, at string, v any) string {
		if items, isList := v.([]any); isList {
			for _, x := range items {
				if found := find(typeName, at, x); found != "" {
					return found
				}
			}
			return ""
		}
		in := g.inputType(typeName)
		o, isObject := v.(map[string]any)
		if in == nil || !isObject {
			return ""
		}
		for _, name := range sortedKeys(o) {
			if g.secretTypes[in.Name+"."+name] {
				return at + "." + name
			}
			if found := find(in.Fields.ForName(name).Type.Name(), at+"."+name, o[name]); found != "" {
				return found
			}
		}
		return ""
	}
	return find(g.typeOf(c, a).Name(), a.Name, v)
}

// spreadSecrets makes the flag of an argument or a field secret in every
// command, when one command marks it so: it is one thing of the API, and its
// value has one rule. One the app gives has no flag, unless a hook set it.
func (g *generator) spreadSecrets() {
	g.secretTypes = g.secretTypeFields()
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			if a == nil || a.Secret || g.chosen[a] || !g.secretPlace(c, a) {
				continue
			}
			if g.givenBy(a) == "" || a.Fill != nil && a.Flag != "" {
				a.Secret, g.spread[a] = true, true
			}
		}
	}
}

// secretPlace is whether an argument, or the field of an input type that it is,
// was marked secret by any command.
func (g *generator) secretPlace(c *commandspec.Command, a *commandspec.Arg) bool {
	if over := g.objectsOver(c, a); len(over) > 0 {
		return g.secretTypes[over[len(over)-1].def.Name+"."+ownName(a)]
	}
	op := g.ops[c]
	return op != nil && g.secretTypes[rootArg(op.Kind, op.Name, a.Name)]
}

// rootArg is an argument of a root field in secretTypes: "mutation login.pin".
func rootArg(kind, field, arg string) string { return kind + " " + field + "." + arg }

// secretVariables are the variables of a document that fill a secret argument
// or field.
func (g *generator) secretVariables(op *ast.OperationDefinition) map[string]bool {
	out := map[string]bool{}
	var walk func(v *ast.Value, typeName string, secret bool)
	walk = func(v *ast.Value, typeName string, secret bool) {
		if v.Kind == ast.Variable && secret {
			out[v.Raw] = true
		}
		in := g.inputType(typeName)
		for _, x := range v.Children {
			name, is := typeName, secret // an item of a list
			if v.Kind == ast.ObjectValue && in != nil {
				name, is = in.Fields.ForName(x.Name).Type.Name(), g.secretTypes[in.Name+"."+x.Name]
			}
			walk(x.Value, name, is)
		}
	}
	var fields func(set ast.SelectionSet, root bool)
	fields = func(set ast.SelectionSet, root bool) {
		eachField(set, func(f *ast.Field, _ ast.SelectionSet) {
			for _, a := range f.Arguments {
				walk(a.Value, f.Definition.Arguments.ForName(a.Name).Type.Name(), root && g.secretTypes[rootArg(string(op.Operation), f.Name, a.Name)])
			}
			fields(f.SelectionSet, false)
		})
	}
	fields(op.SelectionSet, true)
	return out
}

// secretInputs are the names of every secret argument and input field.
func (g *generator) secretInputs() []string {
	var out []string
	for _, c := range g.list.Commands {
		for _, v := range g.secretVars(c) {
			out = append(out, v[strings.LastIndex(v, ".")+1:])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// secretTypeFields are the secret fields of input object types, "Type.field",
// and the secret arguments of root fields: a condition's struct leaves them out.
func (g *generator) secretTypeFields() map[string]bool {
	out := map[string]bool{}
	for _, c := range g.list.Commands {
		op := g.ops[c]
		if op == nil {
			continue
		}
		for _, v := range g.secretVars(c) {
			parts := strings.Split(v, ".")
			arg := op.Field.Arguments.ForName(parts[0])
			if arg == nil {
				continue
			}
			if len(parts) == 1 {
				out[rootArg(op.Kind, op.Name, v)] = true
			}
			t := arg.Type
			for i, name := range parts[1:] {
				in := g.inputType(t.Name())
				if in == nil || in.Fields.ForName(name) == nil {
					break // checkSecretInputs says so
				}
				if i == len(parts)-2 {
					out[in.Name+"."+name] = true
				}
				t = in.Fields.ForName(name).Type
			}
		}
	}
	return out
}
