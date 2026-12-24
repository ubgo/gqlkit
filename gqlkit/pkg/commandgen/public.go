package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// publicNames writes the fields that are named as a secret one and are none,
// each named by a hook (checkPublicFields), and how a document gets to them.
// --select and api graphql see a document without the schema, and would mask a
// badge's token for a session's.
func (p *plan) publicNames(f *goFile, secrets map[string]string) {
	g := p.g
	var public []string
	reach := map[string]bool{}
	for _, name := range sortedKeys(g.schema.Types) {
		d := g.schema.Types[name]
		if d.BuiltIn || d.Kind != ast.Object && d.Kind != ast.Interface {
			continue
		}
		for _, x := range d.Fields {
			if _, named := secrets[x.Name]; !named {
				continue
			}
			if _, secret := g.secretBy(d, x.Name); !secret {
				public, reach[name] = append(public, name+"."+x.Name), true
			}
		}
	}
	if len(public) == 0 {
		return
	}
	for grown := true; grown; {
		grown = false
		for name, d := range g.schema.Types {
			if !reach[name] && isComposite(d) && slices.ContainsFunc(d.Fields, func(x *ast.FieldDefinition) bool { return reach[x.Type.Name()] }) {
				reach[name], grown = true, true
			}
		}
	}
	f.p("Public: []string{%s},", quotedList(public))
	f.p("Leads: map[string]map[string]string{")
	for _, name := range sortedKeys(reach) {
		d := g.schema.Types[name]
		var leads []string
		for _, x := range d.Fields {
			if reach[x.Type.Name()] && !strings.HasPrefix(x.Name, "__") {
				leads = append(leads, fmt.Sprintf("%q: %q", x.Name, x.Type.Name()))
			}
		}
		switch d {
		case g.schema.Query:
			name = commandspec.KindQuery
		case g.schema.Mutation:
			name = commandspec.KindMutation
		}
		if len(leads) > 0 {
			f.p("%q: {%s},", name, strings.Join(leads, ", "))
		}
	}
	f.p("},")
}
