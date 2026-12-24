package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The secrets a command is given; those of an answer are in secrets.go.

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
