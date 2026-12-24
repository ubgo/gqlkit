package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// plan holds the names of the generated package and what is shared between
// its files.
type plan struct {
	g   *generator
	m   *Model
	app string
	// By command: the Go function, the operation, the struct a condition or a
	// wrapper is given, the struct of a command written in Go.
	funcs, ops, args, inputs map[*commandspec.Command]string
	// bases are what a command's exported names start with, by its name.
	bases map[string]string
	// groups is the function of each group, by path.
	groups map[string]string
	// objects are the input types the arguments use, sorted; conditions the
	// ones a condition's struct holds; secret their secret fields.
	objects    []*ast.Definition
	conditions map[string]bool
	secret     map[string]bool
	hasDefault map[string]bool
	// enums are the variables of the long enums.
	enums map[string]string
	// types are the generated types, in the order they are written, and
	// typeNames the Go names of input types and enums.
	types     []*goType
	typeNames map[string]string
	enumTypes []*enumType
	scalars   []string // the ones with a type of their own
	// vars and argTypes are the variables and the arguments of each command,
	// results and rows the names of its answer's types; inputTypes are the
	// input types by their name in the schema.
	vars, argTypes map[*commandspec.Command]*goType
	results, rows  map[*commandspec.Command]string
	inputTypes     map[string]*goType
	// code are the functions the app gives.
	code []*codeField
}

func (g *generator) plan(m *Model) *plan {
	p := &plan{
		g: g, m: m, app: g.list.App.Name,
		funcs: map[*commandspec.Command]string{}, ops: map[*commandspec.Command]string{}, args: map[*commandspec.Command]string{},
		inputs: map[*commandspec.Command]string{}, groups: map[string]string{},
		conditions: map[string]bool{}, hasDefault: map[string]bool{}, enums: map[string]string{},
	}
	var spelled []string
	for _, c := range g.list.Commands {
		spelled = append(spelled, c.Name)
	}
	p.bases = ownNames(spelled, goName)
	names := nameSet{}
	for _, group := range g.groupPaths() {
		p.groups[group] = names.pick(lowerName(group), "Group")
	}
	for _, c := range g.list.Commands {
		name := p.bases[c.Name]
		p.funcs[c] = names.pick(lowerName(c.Name), "Command")
		if added(c) {
			p.inputs[c] = names.pick(name, "Input")
			continue
		}
		p.ops[c] = names.pick(name, "Op")
		if wrapped(c) || c.Confirm != nil && c.Confirm.If != "" {
			p.args[c] = name + "Args"
		}
	}
	p.findObjects(names)
	p.secret = g.secretTypes
	return p
}

// typed is a command as a person types it.
func (p *plan) typed(c *commandspec.Command) string { return strings.TrimSpace(p.app + " " + c.Name) }

// groupPaths are the groups of every command, hidden ones too, sorted.
func (g *generator) groupPaths() []string {
	var out []string
	for _, c := range g.list.Commands {
		for p := commandspec.ParentPath(c.Name); p != ""; p = commandspec.ParentPath(p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// runs is the command a bare group runs: its "list", when that takes no
// words, since a mistyped command would be one.
func (g *generator) runs(group string) *commandspec.Command {
	i := slices.IndexFunc(g.list.Commands, func(c *commandspec.Command) bool { return c.Name == group+" "+g.list.ListVerb })
	if i < 0 {
		return nil
	}
	c := g.list.Commands[i]
	if len(c.PositionalArgs()) > 0 || c.Hidden || added(c) && (len(c.Custom.Positional) > 0 || c.Custom.Passthrough) {
		return nil
	}
	return c
}

// maxInlineValues is how many values of an enum stand where they are used;
// a longer one is a variable.
const maxInlineValues = 12

// findObjects collects the input types and long enums of the arguments.
func (p *plan) findObjects(names nameSet) {
	g := p.g
	seen := map[string]bool{}
	var visit func(name string, conditions bool)
	visit = func(name string, conditions bool) {
		d := g.schema.Types[name]
		if d == nil {
			return
		}
		if g.kindOf(name) == commandspec.ArgEnum && len(d.EnumValues) > maxInlineValues && p.enums[name] == "" {
			p.enums[name] = names.pick(lowerName(name), "Values")
		}
		in := g.inputType(name)
		if in == nil || seen[name] && (!conditions || p.conditions[name]) {
			return
		}
		if !seen[name] {
			p.objects = append(p.objects, in)
		}
		seen[name] = true
		p.conditions[name] = p.conditions[name] || conditions
		for _, f := range in.Fields {
			visit(f.Type.Name(), conditions)
		}
	}
	for _, c := range g.list.Commands {
		op := g.ops[c]
		if op == nil || added(c) {
			continue
		}
		for _, a := range op.Field.Arguments {
			if !g.argDropped(op, a) {
				visit(a.Type.Name(), p.args[c] != "")
			}
		}
	}
	for _, d := range g.documents {
		for _, v := range d.op.VariableDefinitions {
			visit(v.Type.Name(), false)
		}
	}
	slices.SortFunc(p.objects, func(a, b *ast.Definition) int { return strings.Compare(a.Name, b.Name) })
	// A type has defaults when a field of it does, or one of its objects.
	for grown := true; grown; {
		grown = false
		for _, d := range p.objects {
			if !p.hasDefault[d.Name] && slices.ContainsFunc(d.Fields, func(f *ast.FieldDefinition) bool {
				return f.DefaultValue != nil || p.hasDefault[f.Type.Name()]
			}) {
				p.hasDefault[d.Name], grown = true, true
			}
		}
	}
}
