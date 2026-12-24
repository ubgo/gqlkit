package commandgen

import (
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// enumType is an enum of types_gen.go, with the constant of each value.
type enumType struct {
	name, doc string
	graphql   string
	values    [][2]string // constant, value
}

// enumType names a constant for each value: ColorRed. Two that would be one
// (low and LOW) both keep their spelling: Case_low, Case_LOW.
func (p *plan) enumType(n *typeNamer, d *ast.Definition) *enumType {
	e := &enumType{name: p.typeNames[d.Name], doc: d.Description, graphql: d.Name}
	var spelled []string
	for _, v := range d.EnumValues {
		spelled = append(spelled, v.Name)
	}
	names := ownNames(spelled, valueName)
	for _, v := range d.EnumValues {
		what := "the value " + v.Name + " of " + d.Name
		name := e.name + names[v.Name]
		if names[v.Name] != valueName(v.Name) {
			name = e.name + "_" + v.Name // Level_HIGH
		}
		if _, taken := n.owner[name]; taken {
			name = e.name + "_" + v.Name
		}
		n.owner[name] = what
		e.values = append(e.values, [2]string{name, v.Name})
	}
	return e
}

// valueName is an enum value's Go name: IN_USE is InUse.
func valueName(value string) string {
	if strings.ContainsFunc(value, func(r rune) bool { return r >= 'a' && r <= 'z' }) {
		return goName(value)
	}
	return goName(strings.ToLower(value))
}

// enumConst is the constant of an enum value.
func (p *plan) enumConst(typeName, value string) string {
	for _, e := range p.enumTypes {
		if e.graphql != typeName {
			continue
		}
		for _, v := range e.values {
			if v[1] == value {
				return v[0]
			}
		}
	}
	return strconv.Quote(value)
}
