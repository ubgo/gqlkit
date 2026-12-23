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
			f := &commandspec.InputField{Name: fl.Name, Type: fl.Type.String(), Kind: g.typeKind(named)}
			switch fd := g.schema.Types[named]; {
			case fd != nil && fd.Kind == ast.InputObject:
				f.Kind = commandspec.ArgObject
				add(named)
			case fd != nil && fd.Kind == ast.Enum:
				for _, v := range fd.EnumValues {
					f.Choices = append(f.Choices, v.Name)
				}
			}
			t.Fields = append(t.Fields, f)
		}
	}
	for _, c := range g.list.Commands {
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
