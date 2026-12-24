package cligen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/builder"
	"github.com/ubgo/gqlkit/gqlkit/pkg/typegql"
	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
	"github.com/vektah/gqlparser/v2/ast"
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
	// Kind is Query or Mutation.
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

	field *ast.FieldDefinition
	graph *Graph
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
	// Default is what the server takes when the flag is left out, as GraphQL
	// text; the help shows it.
	Default string
	// Required: the command refuses to run without the flag.
	Required    bool
	Annotations Annotations
	// Op is the operation the argument belongs to.
	Op *Operation
}

// Annotation is data for a template: an extension's, or the project's own.
// A template reads it as .Annotations.<AnnotationName>, and a block named
// "<block>@<AnnotationName>" replaces that block on the nodes that have it.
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

// Annotate adds annotations; one of the same name is replaced.
func (o *Operation) Annotate(a ...Annotation) *Operation { o.Annotations.add(a); return o }

// Annotate adds annotations; one of the same name is replaced.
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
	switch len(found) {
	case 0:
		fail("no operation %q in the graph", name)
	case 1:
	default:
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
func (o *Operation) GoName() string { return util.ToPascalCase(o.Name) + util.ToPascalCase(o.Kind) }

// GoName is the Go variable that holds the flag's value: argProjectID.
func (a *Arg) GoName() string { return "arg" + util.ToPascalCase(a.Name) }

// IsList reports a flag that may be given more than once.
func (a *Arg) IsList() bool { return strings.HasPrefix(a.GoType, "[]") }

// IsJSON reports a flag that takes JSON text.
func (a *Arg) IsJSON() bool { return a.GoType == GoJSON }

// FlagFunc is the pflag function that declares the flag: StringSlice, Int.
func (a *Arg) FlagFunc() string {
	elem := strings.TrimPrefix(a.GoType, "[]")
	f := strings.ToUpper(elem[:1]) + elem[1:]
	if a.IsList() {
		f += "Slice"
	}
	return f
}

// Zero is the flag's empty value as Go source.
func (a *Arg) Zero() string {
	switch {
	case a.IsList():
		return "nil"
	case a.GoType == "string":
		return `""`
	case a.GoType == "bool":
		return "false"
	}
	return "0"
}

// FlagHelp is Help with what the flag takes: an enum's values, or JSON; and
// what the server takes without it.
func (a *Arg) FlagHelp() string {
	help := a.Help
	if a.IsJSON() {
		help += " (JSON, or @file)"
	}
	if len(a.Enum) > 0 {
		help += " (" + strings.Join(a.Enum, "|") + ")"
	}
	if a.Default != "" {
		help += " (left out: " + a.Default + ")"
	}
	return strings.TrimSpace(help)
}

// build writes the GraphQL text with gqlkit's own query builder, the one
// every generated SDK uses.
func (o *Operation) build(fields string) string {
	b := builder.NewBaseBuilder(nil, o.Kind, util.ToPascalCase(o.Name), o.Name)
	for _, a := range o.field.Arguments {
		b.SetArg(a.Name, nil, a.Type.String())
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
			op := &Operation{Name: f.Name, Kind: root.kind, Command: commandName(root.kind, f), field: f, graph: g, Annotations: Annotations{}}
			op.Long = strings.TrimSpace(f.Description)
			op.Short, _, _ = strings.Cut(op.Long, "\n")
			if op.Short == "" {
				op.Short = "Run the " + op.Kind + " " + op.Name
			}
			for _, a := range f.Arguments {
				op.Args = append(op.Args, newArg(op, a, types))
			}
			op.Query = op.build(defaultFields(schema, f.Type, nil))
			g.Operations = append(g.Operations, op)
		}
	}
	return g
}

// listTypes are the element types pflag has a list flag for.
var listTypes = []string{"string", "int", "int32", "int64", "float32", "float64", "bool", "uint"}

func newArg(op *Operation, a *ast.ArgumentDefinition, types typegql.TypeMap) *Arg {
	arg := &Arg{Name: a.Name, Type: a.Type.String(), Flag: kebab(a.Name), Op: op, Annotations: Annotations{},
		// pflag reads a word in backquotes as the name of the value.
		Help: strings.ReplaceAll(strings.Join(strings.Fields(a.Description), " "), "`", "'"), Required: a.Type.NonNull && a.DefaultValue == nil}
	if a.DefaultValue != nil {
		arg.Default = a.DefaultValue.String()
	}
	def, elem := op.graph.Schema.Types[a.Type.Name()], a.Type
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
		if elem.Elem != nil || !slices.Contains(listTypes, arg.GoType) {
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

// defaultFields are the fields a command asks for: the scalars and enums of
// the type. A type that has none asks its objects for theirs, so the
// selection is never empty; a union asks for __typename.
func defaultFields(schema *ast.Schema, t *ast.Type, above []string) string {
	def := schema.Types[t.Name()]
	if def.IsLeafType() {
		return ""
	}
	var leaves, objects []string
	for _, f := range def.Fields {
		needsArg := slices.ContainsFunc(f.Arguments, func(a *ast.ArgumentDefinition) bool { return a.Type.NonNull && a.DefaultValue == nil })
		switch {
		case strings.HasPrefix(f.Name, "__") || needsArg:
		case schema.Types[f.Type.Name()].IsLeafType():
			leaves = append(leaves, f.Name)
		case !slices.Contains(above, f.Type.Name()):
			objects = append(objects, f.Name+" { "+defaultFields(schema, f.Type, append(above, def.Name))+" }")
		}
	}
	if len(leaves) > 0 {
		return strings.Join(leaves, " ")
	}
	if len(objects) > 0 {
		return strings.Join(objects, " ")
	}
	return "__typename"
}

// FieldType is the type of a field of the answer by its path below the root
// field ("rows.owner.name"), read from the operation's Query. A path the
// query does not ask for is an error: contribs use it to refuse a misspelt
// column or secret field when generating.
func (o *Operation) FieldType(path string) (*ast.Type, error) {
	root, err := o.rootField()
	if err != nil {
		return nil, err
	}
	set, t := root.SelectionSet, root.Definition.Type
	for _, key := range strings.Split(path, ".") {
		f := findField(set, key)
		if f == nil {
			return nil, fmt.Errorf("%s: the query does not ask for %q (of %q)", o.Name, key, path)
		}
		set, t = f.SelectionSet, f.Definition.Type
	}
	return t, nil
}

func findField(set ast.SelectionSet, key string) *ast.Field {
	for _, s := range set {
		var inner ast.SelectionSet
		switch s := s.(type) {
		case *ast.Field:
			if s.Alias == key {
				return s
			}
		case *ast.InlineFragment:
			inner = s.SelectionSet
		case *ast.FragmentSpread:
			inner = s.Definition.SelectionSet
		}
		if f := findField(inner, key); f != nil {
			return f
		}
	}
	return nil
}

// AnswerKey is the key of the answer in the response's data: the root field,
// or its alias in a query of the project's own.
func (o *Operation) AnswerKey() (string, error) {
	f, err := o.rootField()
	if err != nil {
		return "", err
	}
	return f.Alias, nil
}

// check refuses a graph no command can be generated from.
func (g *Graph) check() error {
	var errs []error
	names := map[string]*Operation{}
	for _, op := range g.Operations {
		op.Command = strings.Join(strings.Fields(op.Command), " ")
		if op.Command == "" || strings.HasPrefix(op.Command, "-") {
			errs = append(errs, fmt.Errorf("%s: %q is no command name", op.Name, op.Command))
		}
		if other := names[op.Command]; other != nil {
			errs = append(errs, fmt.Errorf("%s %s and %s %s are both the command %q: set another Command in a hook", other.Kind, other.Name, op.Kind, op.Name, op.Command))
		}
		names[op.Command] = op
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
