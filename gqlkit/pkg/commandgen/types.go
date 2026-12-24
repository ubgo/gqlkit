package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The Go types of a generated package. Required is a value and optional a
// pointer; only a nullable field of an input object is a commands.Opt, since
// the JSON of a command line can hold null there, which a pointer could not
// tell from a field left out.

// goType is a struct of types_gen.go.
type goType struct {
	name, doc string
	fields    []goField
	// args says that it goes to the app's Go and never into JSON; defaults
	// that it needs withDefaults.
	args, defaults bool
}

// goField is one field. Of a variable, an argument or a field of an input it
// has the schema's type and default.
type goField struct {
	name, goType, json, doc string
	omit                    bool // left out of the JSON when it is not set
	typ                     *ast.Type
	def                     *ast.Value
	secret                  bool
	// text says that it is a text whatever the schema's scalar is: nobody gave
	// the scalar a kind, and a flag takes it as text.
	text bool
}

// enumType is an enum of types_gen.go, with the constant of each value.
type enumType struct {
	name, doc string
	graphql   string
	values    [][2]string // constant, value
}

const typesFile = "types_gen.go"

// place is where a value stands, which decides how "not there" is written.
type place int

const (
	inRequest place = iota // a variable: a pointer
	inInput                // a field of an input object: commands.Opt
	inAnswer               // a field of an answer: a pointer
)

// baseType is the Go type of one value of a named type, without its lists.
func (p *plan) baseType(name string, secret bool) string {
	g := p.g
	if secret {
		return "commands.Secret"
	}
	switch kind := g.kindOf(name); {
	case p.typeNames[name] != "" && (kind == commandspec.ArgEnum || kind == commandspec.ArgObject):
		return p.typeNames[name]
	case kind == commandspec.ArgInt && name == "Int":
		return "int"
	case kind == commandspec.ArgInt, kind == commandspec.ArgFloat:
		return "json.Number"
	case kind == commandspec.ArgBool:
		return "bool"
	case kind == commandspec.ArgTime:
		return "commands.Time"
	case kind == commandspec.ArgDate:
		return "commands.Date"
	case kind == commandspec.ArgJSON, g.anyScalar(name):
		return "json.RawMessage"
	case name == "ID":
		return "commands.ID"
	case g.saidText(name):
		return p.typeNames[name]
	}
	return "string"
}

// wrap puts the lists of a type and "may be null" around the Go type of its
// value. A list and raw JSON are nil when they are not there.
func wrap(t *ast.Type, base string, at place) string {
	goType := base
	if t.Elem != nil {
		goType = "[]" + wrap(t.Elem, base, inAnswer)
	}
	switch {
	case t.NonNull:
		return goType
	case at == inInput:
		return "commands.Opt[" + goType + "]"
	}
	return optional(goType)
}

// optional is a Go type that may be nil.
func optional(goType string) string {
	if strings.HasPrefix(goType, "[]") || goType == "json.RawMessage" {
		return goType
	}
	return "*" + goType
}

// anyScalar is whether a type is a custom scalar nobody named: it may hold
// any JSON.
func (g *generator) anyScalar(name string) bool {
	d := g.schema.Types[name]
	_, builtin := builtinScalarKinds[name]
	_, said := g.cfg.Scalars[name]
	return d != nil && d.Kind == ast.Scalar && !builtin && !said
}

// fieldType is the Go type of a variable or a field of an input object. One
// that is required but has a default may be left out too.
func (p *plan) fieldType(t *ast.Type, def *ast.Value, secret bool, at place) (goType string, omit bool) {
	goType = wrap(t, p.baseType(t.Name(), secret), at)
	if t.NonNull && def != nil {
		return optional(goType), true
	}
	return goType, !t.NonNull
}

// typeNamer gives the types of the package their names. One that is taken
// gets the name of its place in front; where that is taken too the
// generation fails, naming both.
type typeNamer struct {
	owner map[string]string
	errs  []error
}

func (n *typeNamer) name(want, place, what string) string {
	for _, name := range []string{want, place + want} {
		if _, taken := n.owner[name]; !taken {
			n.owner[name] = what
			return name
		}
	}
	n.errs = append(n.errs, fmt.Errorf("the Go type %s of %s is taken by %s, and so is %s%s; rename the command in a hook", want, what, n.owner[want], place, want))
	return want
}

// exported is a GraphQL type's name as an exported Go name.
func exported(name string) string {
	name = strings.TrimLeft(name, "_")
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		return "X" + name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// planTypes names and shapes every type of the package: enums and input types
// from the schema, then the variables, the arguments and the answer of each
// command.
func (p *plan) planTypes() error {
	g := p.g
	n := &typeNamer{owner: map[string]string{"Code": "the app's functions", "Mount": "a function", "MustMount": "a function"}}
	for _, d := range g.documents {
		n.owner[d.name+"Op"] = "the document " + d.name
	}
	for _, c := range g.list.Commands {
		for _, name := range []string{p.ops[c], p.inputs[c]} {
			if doc := strings.TrimPrefix(n.owner[name], "the document "); name != "" && doc != "" {
				n.errs = append(n.errs, fmt.Errorf("m.Document(%q): command %s has %s already; use that one, or give the document another name", doc, c.Name, name))
			}
			if name != "" {
				n.owner[name] = "command " + c.Name
			}
		}
	}
	p.typeNames = map[string]string{}
	p.vars, p.argTypes, p.inputTypes = map[*commandspec.Command]*goType{}, map[*commandspec.Command]*goType{}, map[string]*goType{}
	p.results, p.rows = map[*commandspec.Command]string{}, map[*commandspec.Command]string{}
	enums, scalars := p.usedTypes()
	var spelled []string
	for _, d := range slices.Concat(enums, scalars, p.objects) {
		spelled = append(spelled, d.Name)
	}
	names := ownNames(spelled, exported)
	for _, d := range enums {
		p.typeNames[d.Name] = n.name(names[d.Name], "Enum", "the enum "+d.Name)
	}
	for _, d := range scalars {
		p.typeNames[d.Name] = n.name(names[d.Name], "Scalar", "the scalar "+d.Name)
		p.scalars = append(p.scalars, d.Name)
	}
	for _, d := range p.objects {
		p.typeNames[d.Name] = n.name(names[d.Name], "Input", "the input type "+d.Name)
	}
	for _, d := range enums {
		p.enumTypes = append(p.enumTypes, p.enumType(n, d))
	}
	for _, d := range p.objects {
		p.types = append(p.types, p.inputStruct(d))
	}
	for _, c := range g.list.Commands {
		if !added(c) {
			p.commandTypes(n, c)
		}
	}
	for _, d := range g.documents {
		p.documentTypes(n, d)
	}
	return joinErrors(n.errs)
}

// usedTypes are the enums of the arguments and the answers, by name, and the
// scalars Config.Scalars reads as text: each is a Go type of its own, so that
// one kind of id cannot stand where another belongs.
func (p *plan) usedTypes() (enums, scalars []*ast.Definition) {
	g := p.g
	used := map[string]bool{}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		eachField(set, func(f *ast.Field, _ ast.SelectionSet) {
			if f.Definition != nil {
				used[f.Definition.Type.Name()] = true
			}
			walk(f.SelectionSet)
		})
	}
	for _, d := range p.objects {
		for _, f := range d.Fields {
			used[f.Type.Name()] = true
		}
	}
	for _, c := range g.list.Commands {
		if added(c) {
			continue
		}
		op := g.ops[c]
		for _, a := range op.Field.Arguments {
			if !g.argDropped(op, a) {
				used[a.Type.Name()] = true
			}
		}
		walk(ast.SelectionSet{g.rootOf(c)})
	}
	for _, d := range g.documents {
		walk(d.op.SelectionSet)
		for _, v := range d.op.VariableDefinitions {
			used[v.Type.Name()] = true
		}
	}
	for _, name := range sortedKeys(used) {
		if g.kindOf(name) == commandspec.ArgEnum {
			enums = append(enums, g.schema.Types[name])
		} else if g.saidText(name) {
			scalars = append(scalars, g.schema.Types[name])
		}
	}
	return enums, scalars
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

func (p *plan) inputStruct(d *ast.Definition) *goType {
	name := p.typeNames[d.Name]
	out := &goType{name: name, doc: fmt.Sprintf("%s is the input %s.", name, d.Name), defaults: p.conditions[d.Name] && p.hasDefault[d.Name]}
	var spelled []string
	for _, f := range d.Fields {
		spelled = append(spelled, f.Name)
	}
	names := ownNames(spelled, goName)
	for _, f := range d.Fields {
		secret := p.secret[d.Name+"."+f.Name]
		t, omit := p.fieldType(f.Type, f.DefaultValue, secret, inInput)
		out.fields = append(out.fields, goField{
			name: names[f.Name], goType: t, json: f.Name, doc: f.Description, omit: omit,
			typ: f.Type, def: f.DefaultValue, secret: secret,
		})
	}
	p.inputTypes[d.Name] = out
	return out
}

// commandTypes shapes the types of one command.
func (p *plan) commandTypes(n *typeNamer, c *commandspec.Command) {
	g, op := p.g, p.g.ops[c]
	base, what := p.bases[c.Name], "command "+c.Name
	typed := "`" + p.typed(c) + "`"
	vars := &goType{name: n.name(base+"Vars", "Command", what)}
	vars.doc = vars.name + " are the variables of " + typed + "."
	args := &goType{args: true}
	var spelled []string
	for _, a := range op.Field.Arguments { // a dropped one too: it may come back
		spelled = append(spelled, a.Name)
	}
	names := ownNames(spelled, goName)
	for _, a := range op.Field.Arguments {
		if g.argDropped(op, a) {
			continue
		}
		f := goField{name: names[a.Name], json: a.Name, typ: p.flagType(a.Type), def: a.DefaultValue, secret: g.secretTypes[rootArg(op.Kind, op.Name, a.Name)]}
		f.goType, f.omit = p.fieldType(f.typ, f.def, f.secret, inRequest)
		if f.text = p.textScalar(f.typ); f.text && !f.secret {
			f.goType = strings.ReplaceAll(wrap(f.typ, "string", inRequest), "**", "*")
			if f.omit {
				f.goType = optional(strings.TrimPrefix(f.goType, "*"))
			}
		}
		vars.fields = append(vars.fields, f)
		if given, _ := argOf("", c, a.Name); given != nil && (!given.Filled() || given.Flag != "") {
			if f.def != nil {
				f.doc = f.name + " is " + commandspec.LineText(f.def.String()) + " by default."
			}
			args.fields = append(args.fields, f)
		}
	}
	p.vars[c] = vars
	p.types = append(p.types, vars)
	if name := p.args[c]; name != "" {
		args.name = n.name(name, "Command", what)
		p.args[c], p.argTypes[c] = args.name, args
		args.doc = fmt.Sprintf("%s is what %s is given.", args.name, typed)
		args.defaults = c.Confirm != nil && c.Confirm.If != ""
		p.types = append(p.types, args)
	}
	p.answerTypes(n, c, base, what)
}

// textScalar is whether a variable is of a scalar nobody gave a kind, given by
// a flag as text and not as JSON.
func (p *plan) textScalar(t *ast.Type) bool {
	return p.g.anyScalar(t.Name()) && (t.Elem == nil || t.Elem.Elem == nil)
}

// flagType is the type of an argument as its flag gives it: a list flag has no
// way to say null for an item.
func (p *plan) flagType(t *ast.Type) *ast.Type {
	if t.Elem == nil || t.Elem.Elem != nil || p.g.inputType(t.Name()) != nil || p.g.kindOf(t.Name()) == commandspec.ArgJSON {
		return t
	}
	item, list := *t.Elem, *t
	item.NonNull = true
	list.Elem = &item
	return &list
}

// typesFile writes types_gen.go.
func (p *plan) typesFile() *goFile {
	f := newGoFile(p.m.Package)
	for _, name := range p.scalars {
		f.p("// %s is the scalar %s, a text.\ntype %s string\n", p.typeNames[name], name, p.typeNames[name])
	}
	for _, e := range p.enumTypes {
		f.p("// %s is the enum %s.\ntype %s string\n", e.name, e.graphql, e.name)
		if len(e.values) > 0 {
			f.p("// The values of %s.\nconst (", e.name)
			for _, v := range e.values {
				f.p("%s %s = %q", v[0], e.name, v[1])
			}
			f.p(")\n")
		}
	}
	for _, t := range p.types {
		p.writeType(f, t)
	}
	return f
}

func (p *plan) writeType(f *goFile, t *goType) {
	f.p("%s", comment(t.doc))
	if len(t.fields) == 0 {
		f.p("type %s struct{}\n", t.name)
	} else {
		f.p("type %s struct {", t.name)
		for _, x := range t.fields {
			if strings.TrimSpace(x.doc) != "" {
				f.p("%s", comment(x.doc))
			}
			tag := x.json
			if x.omit {
				tag += ",omitzero"
			}
			if tag = fmt.Sprintf(" `json:%q`", tag); t.args {
				tag = ""
			}
			f.use(x.goType)
			f.p("%s %s%s", x.name, x.goType, tag)
		}
		f.p("}\n")
	}
	if t.defaults {
		p.writeDefaults(f, t)
	}
}

// use notes the package a Go type is of.
func (f *goFile) use(goType string) {
	if strings.Contains(goType, "json.") {
		f.std["encoding/json"] = true
	}
}
