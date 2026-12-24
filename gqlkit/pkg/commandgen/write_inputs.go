package commandgen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// inputsFile writes one check for each input object type the arguments use,
// and the values of the enums too long to stand where they are used.
func (p *plan) inputsFile() *goFile {
	g := p.g
	f := newGoFile(p.m.Package)
	for _, name := range sortedKeys(p.enums) {
		values := enumValues(g.schema.Types[name])
		var names []string
		for _, v := range values {
			names = append(names, p.enumConst(name, v))
		}
		f.p("// %s are the values of %s.", p.enums[name], name)
		f.p("var %s = []%s{\n%s,\n}\n", p.enums[name], p.typeNames[name], strings.Join(names, ",\n"))
		f.p("// check%s takes a value of %s, in any case.", exported(name), name)
		f.p("var check%s = commands.CheckEnum(\n%s,\n)\n", exported(name), strings.ReplaceAll(quotedList(values), ", ", ",\n"))
	}
	for _, d := range p.objects {
		f.p("// check%s checks %s %s.", exported(d.Name), article(strings.ToLower(d.Name)), d.Name)
		f.p("func check%s(o *commands.Object) error {", exported(d.Name))
		f.p("return commands.CheckFields(o, commands.Fields{")
		for _, x := range d.Fields {
			f.p("%q: %s,", x.Name, p.check(x.Type, x.Type.NonNull && x.DefaultValue == nil))
		}
		f.p("})\n}\n")
	}
	return f
}

// check is the check of a value of a type, as Go.
func (p *plan) check(t *ast.Type, required bool) string {
	return mayBe(t, required, p.checkOne(t))
}

// mayBe says of a check whether the value may be null or missing.
func mayBe(t *ast.Type, required bool, check string) string {
	switch {
	case required:
		return "commands.Required(" + check + ")"
	case t.NonNull:
		return "commands.NotNull(" + check + ")"
	}
	return check
}

func (p *plan) checkOne(t *ast.Type) string {
	g := p.g
	if t.Elem != nil {
		return "commands.CheckList(" + p.check(t.Elem, false) + ")"
	}
	name := t.Name()
	switch g.kindOf(name) {
	case commandspec.ArgObject:
		return "commands.CheckObject(check" + exported(name) + ")"
	case commandspec.ArgEnum:
		if p.enums[name] != "" {
			return "check" + exported(name)
		}
		return "commands.CheckEnum(" + quotedList(enumValues(g.schema.Types[name])) + ")"
	case commandspec.ArgInt:
		if name == "Int" {
			return "commands.CheckInt"
		}
		return "commands.CheckWhole"
	case commandspec.ArgFloat:
		return "commands.CheckFloat"
	case commandspec.ArgBool:
		return "commands.CheckBool"
	case commandspec.ArgTime:
		return "commands.CheckTime"
	case commandspec.ArgDate:
		return "commands.CheckDate"
	case commandspec.ArgJSON:
		return "commands.CheckAny"
	}
	switch {
	case name == "ID":
		return "commands.CheckID"
	case g.anyScalar(name):
		return "commands.CheckAny"
	}
	return "commands.CheckString"
}

// flagText is one text a flag gives, of the flag's type: a scalar nobody gave a
// kind is a plain text there.
func (p *plan) flagText(f *goFile, t *ast.Type, text string) string {
	if p.g.anyScalar(t.Name()) {
		return strconv.Quote(text)
	}
	return p.literal(f, t, text)
}

// choices are an argument's values as typed Go arguments: the variable of a
// long enum when they are all of it.
func (p *plan) choices(f *goFile, c *commandspec.Command, a *commandspec.Arg) string {
	t := p.g.typeOf(c, a)
	for t.Elem != nil {
		t = t.Elem
	}
	if v := p.enums[t.Name()]; v != "" && slices.Equal(a.Choices, enumValues(p.g.schema.Types[t.Name()])) {
		return v + "..."
	}
	return p.listed(f, t, a.Choices)
}

// listed are values of one plain type as Go arguments.
func (p *plan) listed(f *goFile, t *ast.Type, values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		one := *t
		for one.Elem != nil {
			one = *one.Elem
		}
		out[i] = p.flagText(f, &one, v)
	}
	return strings.Join(out, ", ")
}

// nearChoices are the values of an enum that a hook's Choices leave out and
// that differ from one of them in case alone.
func (g *generator) nearChoices(a *commandspec.Arg, t *ast.Type) (near []string) {
	for _, v := range enumValues(g.schema.Types[t.Name()]) {
		if !slices.Contains(a.Choices, v) && slices.ContainsFunc(a.Choices, func(c string) bool { return strings.EqualFold(c, v) }) {
			near = append(near, v)
		}
	}
	return near
}

// variableTypes writes the values of the enums a variable may have and the names
// of the input objects, by which api graphql reads one.
func (p *plan) variableTypes(f *goFile) {
	taken := map[string]bool{}
	for _, d := range p.g.schema.Types {
		for _, x := range d.Fields {
			taken[x.Type.Name()] = taken[x.Type.Name()] || d.Kind == ast.InputObject
			for _, a := range x.Arguments {
				taken[a.Type.Name()] = true
			}
		}
	}
	var lines, inputs []string
	for _, name := range sortedKeys(taken) {
		if d := p.g.schema.Types[name]; d != nil && d.Kind == ast.InputObject && taken[name] {
			inputs = append(inputs, name)
		}
		if values := enumValues(p.g.schema.Types[name]); taken[name] && len(values) > 0 && !p.g.schema.Types[name].BuiltIn {
			lines = append(lines, fmt.Sprintf("%q: {%s},", name, quotedList(values)))
		}
	}
	if len(lines) > 0 {
		f.p("Enums: map[string][]string{\n%s\n},", strings.Join(lines, "\n"))
	}
	if len(inputs) > 0 {
		f.p("Inputs: []string{%s},", quotedList(inputs))
	}
}
