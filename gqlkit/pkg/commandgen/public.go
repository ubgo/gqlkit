package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// publicNames writes the names of the secret fields, the types with a condition
// of their own, the fields that are named as a secret one and are none,
// each named by a hook (checkPublicFields), and how a document gets to them.
// --select and api graphql see a document without the schema, and would mask a
// badge's token for a session's.
func (p *plan) publicNames(f *goFile, secrets map[string]string) {
	g := p.g
	var public, own []string // own: secret by another condition than the name's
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
			key := name + "." + x.Name
			switch when, secret := g.secretBy(d, x.Name); {
			case !secret:
				public, reach[name] = append(public, key), true
			case when != secrets[x.Name] && d.Kind == ast.Object:
				own, reach[name] = append(own, fmt.Sprintf("%q: %q,", key, when)), true
			}
		}
	}
	f.p("Secrets: map[string]string{")
	for _, line := range own {
		f.p("%s", line)
	}
	for _, name := range sortedKeys(secrets) {
		f.p("%q: %q,", name, secrets[name])
	}
	f.p("},")
	if len(reach) == 0 {
		return
	}
	if len(public) > 0 {
		f.p("Public: []string{%s},", quotedList(public))
	}
	p.leads(f, reach)
}

// leads writes which type a field gives, for the types on the way to those of
// reach.
func (p *plan) leads(f *goFile, reach map[string]bool) {
	g := p.g
	for grown := true; grown; {
		grown = false
		for name, d := range g.schema.Types {
			if !reach[name] && isComposite(d) && slices.ContainsFunc(d.Fields, func(x *ast.FieldDefinition) bool { return reach[x.Type.Name()] }) {
				reach[name], grown = true, true
			}
		}
	}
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
