package commandgen

import (
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// fillInputs fills List.Inputs with every input object type the commands'
// arguments reach, at any depth, from the schema: the runner checks an
// input object's JSON against it. It runs after the hooks.
func (g *generator) fillInputs() {
	inputs := map[string]*commandspec.InputType{}
	var add func(name string)
	add = func(name string) {
		def := g.schema.Types[name]
		if def == nil || def.Kind != ast.InputObject || inputs[name] != nil {
			return
		}
		t := &commandspec.InputType{Fields: []*commandspec.InputField{}}
		inputs[name] = t
		for _, fl := range def.Fields {
			named := fl.Type.Name()
			f := &commandspec.InputField{Name: fl.Name, Type: fl.Type.String(), Kind: g.typeKind(named), HasDefault: fl.DefaultValue != nil}
			f.Default, _ = plainValue(commandspec.PlainValue(fl.DefaultValue)) // plain JSON always reads back
			f.Choices = enumValues(g.schema.Types[named])
			if fd := g.schema.Types[named]; fd != nil && fd.Kind == ast.InputObject {
				f.Kind = commandspec.ArgObject
				add(named)
			}
			t.Fields = append(t.Fields, f)
		}
	}
	for _, c := range g.list.Commands {
		// The document's variables too: a hook may have taken away the
		// argument that is the whole object and kept its fields'.
		if op := g.operationOf(c.Document); op != nil {
			for _, v := range op.VariableDefinitions {
				add(v.Type.Name())
			}
		}
		for _, a := range c.Args {
			if a.Field == "" {
				add(commandspec.NamedType(a.Type))
			}
		}
	}
	g.list.Inputs = nil
	if len(inputs) > 0 {
		g.list.Inputs = inputs
	}
	g.fillTypes()
}

// fillTypes fills List.Types: every enum and custom scalar an argument of a
// generated command has in the schema, where the list says nothing of it
// or something else, and every scalar Config.Scalars says is text
// (commandspec.ArgString): a scalar it does not name has a text flag too,
// but its JSON may be anything.
func (g *generator) fillTypes() {
	g.list.Types = nil
	said := g.list.TypesNamed()
	add := func(name string) {
		d := g.schema.Types[name]
		if d == nil || d.Kind != ast.Enum && d.Kind != ast.Scalar || slices.Contains(builtinScalars, name) {
			return
		}
		want := &commandspec.InputField{Name: name, Type: name, Kind: g.typeKind(name), Choices: enumValues(d)}
		_, named := g.cfg.Scalars[name]
		isText := named && want.Kind == commandspec.ArgString
		if has := said(name); has != nil && has.Kind == want.Kind && slices.Equal(has.Choices, want.Choices) && !isText {
			return
		}
		if want.Kind == commandspec.ArgString && !named {
			want.Kind = "" // no other kind says this: ArgJSON is one the app gave
		}
		if g.list.Types == nil {
			g.list.Types = map[string]*commandspec.InputField{}
		}
		g.list.Types[name] = want
	}
	for _, c := range g.list.Commands {
		if op := g.operationOf(c.Document); op != nil {
			for _, v := range op.VariableDefinitions {
				add(v.Type.Name())
			}
		}
	}
	for _, in := range g.list.Inputs {
		for _, f := range in.Fields {
			if f.Kind == commandspec.ArgString {
				add(commandspec.NamedType(f.Type))
			}
		}
	}
}
