package commandgen

import (
	"cmp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// builtinScalarKinds maps GraphQL's own scalars to kinds.
var builtinScalarKinds = map[string]string{
	"String":  commandspec.ArgString,
	"ID":      commandspec.ArgString,
	"Int":     commandspec.ArgInt,
	"Float":   commandspec.ArgFloat,
	"Boolean": commandspec.ArgBool,
}

// wholeArgPlaceholder is replaced by the argument's flag name in
// Config.InputObjects.WholeFlag.
const wholeArgPlaceholder = "<arg>"

// kindOf is how a value of a named type is read: Config.Scalars first, then
// the type itself. A custom scalar nobody named is a text.
func (g *generator) kindOf(typeName string) string {
	if k, ok := g.cfg.Scalars[typeName]; ok {
		return k
	}
	if k, ok := builtinScalarKinds[typeName]; ok {
		return k
	}
	if d := g.schema.Types[typeName]; d != nil {
		switch d.Kind {
		case ast.Enum:
			return commandspec.ArgEnum
		case ast.InputObject:
			return commandspec.ArgObject
		}
	}
	return commandspec.ArgString
}

// inputType is the input object type of a name, nil for any other type, and
// for one Config.Scalars reads as JSON.
func (g *generator) inputType(name string) *ast.Definition {
	if g.kindOf(name) != commandspec.ArgObject {
		return nil
	}
	return g.schema.Types[name]
}

// buildArgs makes a command's arguments in the order of the schema: an input
// object as JSON, then the fields that have flags.
func (g *generator) buildArgs(c *commandspec.Command, op *Operation) {
	for _, a := range op.Field.Arguments {
		if !g.argDropped(op, a) {
			g.addArg(c, a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description, true)
		}
	}
	g.nameArgs(c)
}

// addArg adds one argument, or a field of one, and the fields under it down
// to Config.InputObjects.Flatten. required says that all above it are sent.
func (g *generator) addArg(c *commandspec.Command, name, variable, field string, t *ast.Type, def *ast.Value, doc string, required bool) {
	required = required && t.NonNull && def == nil
	a := &commandspec.Arg{
		Name: name, Var: variable, Field: field, Type: t.String(), Kind: g.kindOf(t.Name()), List: t.Elem != nil,
		Required: required, Doc: strings.TrimSpace(doc),
	}
	in := g.inputType(t.Name())
	switch {
	case in != nil && a.List, a.List && t.Elem.Elem != nil:
		a.Kind = commandspec.ArgJSON // each flag is JSON: an object, or the whole list of lists
	case a.Kind == commandspec.ArgEnum:
		a.Choices = enumValues(g.schema.Types[t.Name()])
	}
	if def != nil {
		g.defaults[a] = plainValue(def) // in a.Default once the hooks have run
	}
	g.facts[a], g.commandOf[a] = readFacts(a, argFacts), c
	c.Args = append(c.Args, a)
	if in == nil || a.List || strings.Count(name, ".") >= g.inputLevels() {
		return
	}
	for _, f := range in.Fields {
		path := strings.TrimPrefix(field+"."+f.Name, ".")
		g.addArg(c, name+"."+f.Name, variable, path, f.Type, f.DefaultValue, f.Description, required)
	}
}

// inputLevels is how many levels of an input object become flags.
func (g *generator) inputLevels() int {
	if f := g.cfg.InputObjects.Flatten; f != nil {
		return *f
	}
	return DefaultFlatten
}

// argDropped reports whether FilterArgs drops an argument.
func (g *generator) argDropped(op *Operation, a *ast.ArgumentDefinition) bool {
	for _, keep := range g.opts.argFilters {
		if !keep(op, a) {
			return true
		}
	}
	return false
}

// nameArgs gives every argument its flag. A field's is its own name, however
// deep it is (--title, --width for style.width), unless
// Config.InputObjects.Prefix asks for the whole path or two flags would be one:
// then every field of that name has it (--input-style-width).
func (g *generator) nameArgs(c *commandspec.Command) {
	short := map[string]int{}
	name := func(a *commandspec.Arg, base string) string {
		flag := g.flagName(base)
		if a.Kind == commandspec.ArgObject {
			flag = strings.ReplaceAll(cmp.Or(g.cfg.InputObjects.WholeFlag, DefaultWholeFlag), wholeArgPlaceholder, flag)
		}
		return flag
	}
	for _, a := range c.Args {
		short[name(a, ownName(a))]++
	}
	for _, a := range c.Args {
		a.Flag = name(a, ownName(a))
		if a.Field != "" && (g.cfg.InputObjects.Prefix || short[a.Flag] > 1) {
			was := a.Flag
			a.Flag = name(a, a.Name)
			if !g.cfg.InputObjects.Prefix {
				g.note(c, "--%s would be the flag of several arguments, so %s is --%s", was, a.Name, a.Flag)
			}
		}
		g.flags[a] = a.Flag
	}
}

// ownName is the last name of an argument's path.
func ownName(a *commandspec.Arg) string { return a.Name[strings.LastIndex(a.Name, ".")+1:] }

// flagName renders a dotted path as a flag with Naming.Flag, kebab case by
// default, each name of the path on its own.
func (g *generator) flagName(path string) string {
	render := g.cfg.Naming.Flag
	if render == nil {
		render = commandspec.Kebab
	}
	var parts []string
	for _, p := range strings.Split(path, ".") {
		// A name of underscores only ("_") has no words.
		parts = append(parts, cmp.Or(render(p), "arg"))
	}
	return strings.Join(parts, "-")
}

// enumValues are an enum type's values; nil for any other type.
func enumValues(d *ast.Definition) []string {
	if d == nil || d.Kind != ast.Enum {
		return nil
	}
	out := make([]string, len(d.EnumValues))
	for i, v := range d.EnumValues {
		out[i] = v.Name
	}
	return out
}

// typeOf is the GraphQL type of an argument.
func (g *generator) typeOf(c *commandspec.Command, a *commandspec.Arg) *ast.Type {
	t := g.ops[c].Field.Arguments.ForName(a.Var).Type
	if a.Field == "" {
		return t
	}
	for _, name := range strings.Split(a.Field, ".") {
		t = g.schema.Types[t.Name()].Fields.ForName(name).Type
	}
	return t
}

// plain is whether an argument is one value that is no JSON.
func plain(a *commandspec.Arg) bool {
	return a.Kind != commandspec.ArgJSON && a.Kind != commandspec.ArgObject
}
