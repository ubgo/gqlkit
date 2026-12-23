package commandgen

import (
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
}
