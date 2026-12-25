package cligen

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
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
	mask  []string // the paths of the answer that are secrets
	file  string   // the project's query file, and the query in it
	query string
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
	Required bool
	// Hidden: the value is a secret, and nothing shows it.
	Hidden      bool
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

func (a *Annotations) add(node string, list []Annotation) {
	if *a == nil {
		*a = Annotations{}
	}
	for _, an := range list {
		name := an.AnnotationName()
		if name == "" {
			fail("%s: an annotation (%T) has no name", node, an)
		}
		if have, ok := (*a)[name]; ok && !reflect.DeepEqual(have, an) {
			fail("%s already has the annotation %s: put both into one", node, name)
		}
		(*a)[name] = an
	}
}

// Annotate adds annotations. A second one of the same name ends the
// generation with an error: it would take the place of the first.
func (o *Operation) Annotate(a ...Annotation) *Operation { o.Annotations.add(o.Name, a); return o }

// Annotate adds annotations. A second one of the same name ends the
// generation with an error: it would take the place of the first.
func (a *Arg) Annotate(an ...Annotation) *Arg {
	a.Annotations.add(a.Op.Name+"."+a.Name, an)
	return a
}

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
		if op != nil && (op.Name == name || op.Kind+" "+op.Name == name) {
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
func (o *Operation) GoName() string { return util.ToPascalCase(o.Name) + util.ToPascalCase(o.Kind) }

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
		typ := a.Type.String()
		if a.Type.NonNull && a.DefaultValue != nil { // else the request is invalid without the flag
			typ += " = " + a.DefaultValue.String()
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

// Mask makes a field of the answer a secret. The path is below the root
// field, by the names of the schema or the aliases of the query; every place
// where the query asks for that field is masked. A path it does not ask for
// is an error.
func (o *Operation) Mask(path string) error {
	root, err := o.rootField()
	if err != nil {
		return err
	}
	var asked, named []string // the same field, as the answer and as the schema calls it
	var walk func(set ast.SelectionSet, answer, schema string)
	walk = func(set ast.SelectionSet, answer, schema string) {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				asked, named = append(asked, answer+s.Alias), append(named, schema+s.Name)
				walk(s.SelectionSet, answer+s.Alias+".", schema+s.Name+".")
			case *ast.InlineFragment:
				walk(s.SelectionSet, answer, schema)
			case *ast.FragmentSpread:
				walk(s.Definition.SelectionSet, answer, schema)
			}
		}
	}
	walk(root.SelectionSet, "", "")
	found := false
	for i := range asked {
		if asked[i] != path && named[i] != path {
			continue
		}
		found = true
		for k := range asked {
			if named[k] == named[i] && !slices.Contains(o.mask, asked[k]) {
				o.mask = append(o.mask, asked[k])
			}
		}
	}
	if !found {
		return fmt.Errorf("%s: the query does not ask for %q", o.Name, path)
	}
	return nil
}

// Masked are the paths in the answer that are secrets.
func (o *Operation) Masked() []string { return o.mask }

// Hidden names the arguments that are secrets.
func (o *Operation) Hidden() []string {
	var names []string
	for _, a := range o.Args {
		if a.Hidden {
			names = append(names, a.Name)
		}
	}
	return names
}

// LeftOut is what the server takes when the argument is not sent, as JSON:
// the default in the query, else in the schema; empty when there is none.
func (a *Arg) LeftOut() (string, error) {
	def, err := a.Op.parse()
	if err != nil {
		return "", err
	}
	value := a.Op.field.Arguments.ForName(a.Name).DefaultValue
	if v := def.VariableDefinitions.ForName(a.Name); v != nil && v.DefaultValue != nil {
		value = v.DefaultValue
	}
	if value == nil {
		return "", nil
	}
	v, _ := value.Value(nil) // only a variable can fail, and a default has none
	text, err := json.Marshal(v)
	return string(text), err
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

var goTypes = []string{"string", "bool", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64"}

// checkNodes refuses what no hook after this one could work with.
func (g *Graph) checkNodes() error {
	for _, op := range g.Operations {
		if op == nil || slices.Contains(op.Args, nil) {
			return errors.New("a hook put nil among the operations or arguments")
		}
		if op.graph == nil {
			return fmt.Errorf("a hook made the operation %q: only those of the schema can be commands", op.Name)
		}
	}
	return nil
}

// typeable is a word a person can type as a command or a flag.
var typeable = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// check refuses a graph no command can be generated from.
func (g *Graph) check() error {
	var errs []error
	if len(g.Operations) == 0 {
		return errors.New("no operation to generate a command for: the schema has none, or a hook took them all out")
	}
	names, goNames := map[string]*Operation{}, map[string]*Operation{}
	for _, op := range g.Operations {
		if other := goNames[op.GoName()]; other != nil && other.Name == op.Name {
			errs = append(errs, fmt.Errorf("%s %s is in the graph twice: an operation is one command", op.Kind, op.Name))
		} else if other != nil {
			errs = append(errs, fmt.Errorf("%s and %s are both %s in Go: take one out in a hook", other.Name, op.Name, op.GoName()))
		}
		goNames[op.GoName()] = op
		for _, a := range op.Args {
			if a.GoType != GoJSON && !slices.Contains(goTypes, a.Elem()) || a.GoType == "[]uint8" {
				errs = append(errs, fmt.Errorf("%s.%s: GoType %q is none a flag has: string, bool, a number, a list of one of these (not of uint8, which Go sends as text), or %s", op.Name, a.Name, a.GoType, GoJSON))
			}
			if !typeable.MatchString(a.Flag) {
				errs = append(errs, fmt.Errorf("%s: %q, for the argument %s, is no flag name", op.Name, a.Flag, a.Name))
			}
		}
		op.Command = strings.Join(strings.Fields(op.Command), " ")
		words := strings.Fields(op.Command)
		if len(words) == 0 || slices.ContainsFunc(words, func(w string) bool { return !typeable.MatchString(w) }) {
			errs = append(errs, fmt.Errorf("%s: %q is no command name", op.Name, op.Command))
		} else if words[0] == "help" || words[0] == "completion" {
			errs = append(errs, fmt.Errorf("%s: %q is cobra's own command", op.Name, words[0]))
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
