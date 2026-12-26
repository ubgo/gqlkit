package cligen

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/builder"
	"github.com/ubgo/gqlkit/gqlkit/pkg/typegql"
	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/lexer"
)

// Kinds of an Operation.
const (
	Query    = "query"
	Mutation = "mutation"
)

// GoJSON is the Arg.GoType of an argument given as JSON text: an input
// object, a list of them, or the scalar JSON.
const GoJSON = "json.RawMessage"

// Graph is the schema as the templates see it: plain data, one Operation per
// root field. Hooks change it before the templates run.
type Graph struct {
	// Package is the name of the generated Go package.
	Package string
	// Operations are the commands, in schema order, queries first. Take one
	// out to generate no command for it.
	Operations []*Operation
	// Schema is the parsed SDL, for a hook that needs more than Operations.
	Schema *ast.Schema
	// Annotations are for the templates that render once per package.
	Annotations Annotations
}

// Operation is one root field of the schema and the command made from it.
type Operation struct {
	// Name is the root field (deleteProject).
	Name string
	// Kind is "query" or "mutation": the constants Query and Mutation.
	Kind string
	// Command is the command's words ("projects delete").
	Command string
	// Short, Long and Example are the help texts.
	Short, Long, Example string
	// Query is the GraphQL text to send. Its variables are the Args, by name.
	Query string
	// Args are the arguments, in schema order.
	Args        []*Arg
	Annotations Annotations

	// Def is the root field in the schema.
	Def *ast.FieldDefinition
}

// Arg is one argument of an Operation.
type Arg struct {
	// Name is the argument and the GraphQL variable (projectId).
	Name string
	// Type is the GraphQL type ("[ID!]!").
	Type string
	// GoType is the Go type of the value: a basic type, a slice of one, or
	// GoJSON.
	GoType string
	// Enum are the values of an enum type; empty for any other.
	Enum []string
	// Flag is the flag's name ("project-id", "input-json"); Help its text.
	Flag, Help string
	// Default is what the server takes when the flag is left out, as it is
	// written in the schema; the help shows it, and it is not sent.
	Default string
	// Required: the server refuses the request without it; the help says so.
	Required    bool
	Annotations Annotations
	// Op is the operation the argument belongs to.
	Op *Operation
}

// Annotation is data for a template: an extension's, or the project's own.
// A template reads it as .Annotations.<AnnotationName>, and a block named
// "<block>/<AnnotationName>" replaces that block on the nodes that have it.
type Annotation interface{ AnnotationName() string }

// Annotations are a node's annotations by name.
type Annotations map[string]any

func (a *Annotations) add(list []Annotation) {
	if *a == nil {
		*a = Annotations{}
	}
	for _, an := range list {
		(*a)[an.AnnotationName()] = an
	}
}

// Annotate adds annotations; one of the same name replaces the first.
func (g *Graph) Annotate(a ...Annotation) *Graph { g.Annotations.add(a); return g }

// Annotate adds annotations; one of the same name replaces the first.
func (o *Operation) Annotate(a ...Annotation) *Operation { o.Annotations.add(a); return o }

// Annotate adds annotations; one of the same name replaces the first.
func (a *Arg) Annotate(an ...Annotation) *Arg { a.Annotations.add(an); return a }

// hookError carries a mistake of a hook (a name the schema does not have)
// out of the chained calls; Render returns it as an error.
type hookError struct{ error }

func fail(format string, args ...any) { panic(hookError{fmt.Errorf(format, args...)}) }

// Op is the operation of a root field. "query ping" and "mutation ping" name
// the kind where the schema has both. A name the schema does not have ends
// the generation with an error that says so.
func (g *Graph) Op(name string) *Operation {
	var found []*Operation
	for _, op := range g.Operations {
		if op.Name == name || op.Kind+" "+op.Name == name {
			found = append(found, op)
		}
	}
	if len(found) == 0 {
		fail("no operation %q in the graph", name)
	}
	if len(found) > 1 {
		fail("%q is a query and a mutation: say \"query %s\" or \"mutation %s\"", name, name, name)
	}
	return found[0]
}

// Arg is an argument by name; a name the operation does not have ends the
// generation with an error that says so.
func (o *Operation) Arg(name string) *Arg {
	i := slices.IndexFunc(o.Args, func(a *Arg) bool { return a.Name == name })
	if i < 0 {
		fail("%s has no argument %q", o.Name, name)
	}
	return o.Args[i]
}

// Select sets the fields the query asks for ("id name owner { id }") and
// keeps the rest of the query as generated.
func (o *Operation) Select(fields string) *Operation {
	o.Query = o.build(fields)
	return o
}

// GoName is the Go name of the operation: ProjectsQuery, DeleteProjectMutation.
func (o *Operation) GoName() string { return pascal(o.Name) + pascal(o.Kind) }

// GoName is the Go variable that holds the flag's value: argProjectID. The
// second of two arguments that give one name (fooBar, foo_bar) gets a _.
func (a *Arg) GoName() string {
	name := "arg" + util.ToPascalCase(a.Name)
	for _, before := range a.Op.Args {
		if before == a {
			break
		}
		if util.ToPascalCase(before.Name) == util.ToPascalCase(a.Name) {
			name += "_"
		}
	}
	return name
}

// IsList reports a flag that may be given more than once.
func (a *Arg) IsList() bool { return strings.HasPrefix(a.GoType, "[]") }

// IsJSON reports a flag that takes JSON text.
func (a *Arg) IsJSON() bool { return a.GoType == GoJSON }

// Elem is GoType, or the type of a list's values.
func (a *Arg) Elem() string { return strings.TrimPrefix(a.GoType, "[]") }

// FlagHelp is Help with what the flag takes: an enum's values, or JSON; and
// whether the server needs it, or what it takes without it.
func (a *Arg) FlagHelp() string {
	help := a.Help
	if a.IsJSON() {
		help += " (JSON, or @file)"
	}
	if len(a.Enum) > 0 {
		help += " (" + strings.Join(a.Enum, "|") + ")"
	}
	if a.Required {
		help += " (required)"
	}
	if a.Default != "" {
		help += " (left out: " + a.Default + ")"
	}
	return strings.TrimSpace(strings.ReplaceAll(help, "`", "'")) // in a default too
}

// build writes the GraphQL text with gqlkit's own query builder, the one
// every generated SDK uses.
func (o *Operation) build(fields string) string {
	b := builder.NewBaseBuilder(nil, o.Kind, pascal(o.Name), o.Name)
	for _, a := range o.Def.Arguments {
		typ := a.Type.String()
		if a.DefaultValue != nil { // the server's own counts when the flag is left out, and a ! would ask for one here
			typ = strings.TrimSuffix(typ, "!")
		}
		b.SetArg(a.Name, nil, typ)
	}
	if fields != "" {
		b.GetSelection().AddField(fields)
	}
	return b.BuildQuery()
}

// newGraph builds the Graph of a schema. Every decision is made here, one
// per schema item, and none has a setting: hooks change the result.
func newGraph(schema *ast.Schema, pkg string) *Graph {
	g := &Graph{Package: pkg, Schema: schema, Annotations: Annotations{}}
	types := typegql.Build(typegql.BuiltInTypes())
	for _, root := range []struct {
		kind string
		def  *ast.Definition
	}{{Query, schema.Query}, {Mutation, schema.Mutation}} {
		if root.def == nil {
			continue
		}
		for _, f := range root.def.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			op := &Operation{Name: f.Name, Kind: root.kind, Command: commandName(root.kind, f), Def: f, Annotations: Annotations{}}
			op.Long = strings.TrimSpace(f.Description)
			op.Short, _, _ = strings.Cut(op.Long, "\n")
			if op.Short == "" {
				op.Short = "Run the " + op.Kind + " " + op.Name
			}
			for _, a := range f.Arguments {
				op.Args = append(op.Args, newArg(schema, op, a, types))
			}
			op.Select(defaultFields(schema, f.Type))
			g.Operations = append(g.Operations, op)
		}
	}
	return g
}

func newArg(schema *ast.Schema, op *Operation, a *ast.ArgumentDefinition, types typegql.TypeMap) *Arg {
	arg := &Arg{Name: a.Name, Type: a.Type.String(), Flag: kebab(a.Name), Op: op, Annotations: Annotations{},
		// pflag reads a word in backquotes as the name of the value.
		Help: strings.ReplaceAll(strings.Join(strings.Fields(a.Description), " "), "`", "'"), Required: a.Type.NonNull && a.DefaultValue == nil}
	if a.DefaultValue != nil {
		arg.Default = sourceOf(a.DefaultValue)
	}
	def, elem := schema.Types[a.Type.Name()], a.Type
	if elem.Elem != nil {
		elem = elem.Elem
	}
	switch entry, known := types[a.Type.Name()]; {
	case def.Kind == ast.Enum:
		arg.GoType = "string"
		for _, v := range def.EnumValues {
			arg.Enum = append(arg.Enum, v.Name)
		}
	case def.Kind == ast.InputObject || entry.GoType == GoJSON:
		arg.GoType = GoJSON
	case known && entry.GoImport == "":
		arg.GoType = entry.GoType
	default: // Time and the project's own scalars travel as text.
		arg.GoType = "string"
	}
	if a.Type.Elem != nil && arg.GoType != GoJSON {
		if elem.Elem != nil {
			arg.GoType, arg.Enum = GoJSON, nil
		} else {
			arg.GoType = "[]" + arg.GoType
		}
	}
	if arg.GoType == GoJSON {
		arg.Flag += "-json"
	}
	return arg
}

// sourceOf is a value as it is written in the schema.
func sourceOf(v *ast.Value) string {
	text := v.Position.Src.Input
	text = text[offset(text, v.Position.Start):]
	for lex, depth := lexer.New(&ast.Source{Input: text}), 0; ; {
		token, err := lex.ReadToken()
		switch token.Kind {
		case lexer.BracketL, lexer.BraceL:
			depth++
		case lexer.BracketR, lexer.BraceR:
			depth--
		}
		if depth == 0 || err != nil {
			return text[:offset(text, token.Pos.End)]
		}
	}
}

// offset is where the letter n of s begins: gqlparser counts letters.
func offset(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}

// defaultFields are the fields a command asks for: the scalars and enums of
// the type. A type that has none is asked for those of its objects, and no
// deeper: the text would double with each layer. A selection is never empty: a
// union, and a type with nothing to ask for, is asked for __typename.
func defaultFields(schema *ast.Schema, t *ast.Type) string {
	def := schema.Types[t.Name()]
	if def.IsLeafType() {
		return ""
	}
	leaves, objects := plainFields(schema, def)
	if len(leaves) == 0 {
		for _, f := range objects {
			below, _ := plainFields(schema, schema.Types[f.Type.Name()])
			leaves = append(leaves, f.Name+" { "+cmp.Or(strings.Join(below, " "), "__typename")+" }")
		}
	}
	return cmp.Or(strings.Join(leaves, " "), "__typename")
}

// plainFields are the scalars and enums of a type, and its objects; a field
// that needs an argument is neither.
func plainFields(schema *ast.Schema, def *ast.Definition) (leaves []string, objects ast.FieldList) {
	for _, f := range def.Fields {
		needsArg := slices.ContainsFunc(f.Arguments, func(a *ast.ArgumentDefinition) bool { return a.Type.NonNull && a.DefaultValue == nil })
		switch {
		case strings.HasPrefix(f.Name, "__") || needsArg:
		case schema.Types[f.Type.Name()].IsLeafType():
			leaves = append(leaves, f.Name)
		default:
			objects = append(objects, f)
		}
	}
	return leaves, objects
}

// check refuses what the default naming can make of a schema and no program
// can have: two operations with one name, two flags with one name.
func (g *Graph) check() error {
	var errs []error
	if len(g.Operations) == 0 {
		return errors.New("there is no query and no mutation to make a command of: the schema's files have none, or a hook took them out")
	}
	names, goNames := map[string]*Operation{}, map[string]*Operation{}
	for _, op := range g.Operations {
		if other := goNames[op.GoName()]; other != nil {
			errs = append(errs, fmt.Errorf("%s and %s are both %s in Go: take one out in a hook", other.Name, op.Name, op.GoName()))
		}
		goNames[op.GoName()] = op
		words := strings.Fields(op.Command)
		op.Command = strings.Join(words, " ")
		if len(words) == 0 || words[0] == "help" || words[0] == "completion" {
			errs = append(errs, fmt.Errorf("%s: the command %q is empty or cobra's own: set another Command in a hook", op.Name, op.Command))
		}
		if other := names[op.Command]; other != nil {
			errs = append(errs, fmt.Errorf("%s %s and %s %s are both the command %q: set another Command in a hook", other.Kind, other.Name, op.Kind, op.Name, op.Command))
		}
		names[op.Command] = op
		flags := map[string]bool{"help": true}
		for _, a := range op.Args {
			if flags[a.Flag] {
				errs = append(errs, fmt.Errorf("%s: the command has a flag --%s already: set another Flag on the argument %s in a hook", op.Name, a.Flag, a.Name))
			}
			flags[a.Flag] = true
			if a.Flag == "" {
				errs = append(errs, fmt.Errorf("%s: the flag of the argument %s has no name: set another Flag in a hook", op.Name, a.Name))
			}
			if a.GoType == "[]uint8" || a.GoType == "[]byte" {
				errs = append(errs, fmt.Errorf("%s: the argument %s has the GoType %s, which Go writes to JSON as one text: take []uint16", op.Name, a.Name, a.GoType))
			}
		}
	}
	for _, op := range g.Operations {
		words := strings.Fields(op.Command)
		for i := 1; i < len(words); i++ {
			if group := strings.Join(words[:i], " "); names[group] != nil {
				errs = append(errs, fmt.Errorf("%q is the command of %s and the group of %q: set another Command in a hook", group, names[group].Name, op.Command))
			}
		}
	}
	return errors.Join(errs...)
}
