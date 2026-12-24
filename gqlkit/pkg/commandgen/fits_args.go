package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// operationOf is the operation of a document the generator checked, or nil.
func (g *generator) operationOf(doc string) *ast.OperationDefinition {
	q := g.docs[doc]
	if doc == "" || q == nil || len(q.Operations) == 0 {
		return nil
	}
	return q.Operations[0]
}

// documentFits checks a command's document (a hook may have written it)
// against its arguments and what the runner reads of the answer: every
// argument's variable is one the document takes, every variable it needs
// is an argument's, and the root field answers under the command's Field
// with as many list levels as Returns says.
func (g *generator) documentFits(c *commandspec.Command) []error {
	op := g.operationOf(c.Document)
	if op == nil || c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		return nil
	}
	errs := g.oneOperation("Document", c.Document)
	sent := map[string]bool{}
	for _, a := range c.Args {
		way := giver(a)
		if op.VariableDefinitions.ForName(a.Var) == nil && !sent[a.Var] && way != "" {
			var has []string
			for _, v := range op.VariableDefinitions {
				has = append(has, "$"+v.Variable)
			}
			errs = append(errs, misfit("Document", "it has no variable $%s, so what %s gives is never used; it has %s: add the variable, or take the argument out of Args", a.Var, way, someNames(has)))
		}
		sent[a.Var] = true
		errs = append(errs, g.fieldFits(op, a)...)
	}
	for _, v := range op.VariableDefinitions {
		if v.Type.NonNull && v.DefaultValue == nil && !sent[v.Variable] {
			errs = append(errs, misfit("Document", "it needs $%s, which no argument sends (an argument's Var names it)", v.Variable))
		} else if v.Type.NonNull && v.DefaultValue == nil {
			errs = append(errs, g.alwaysSent(c, v)...)
		}
	}
	if c.Kind != commandspec.KindCustom && c.Kind != string(op.Operation) {
		errs = append(errs, softError{misfit("Kind", "%s, and the document is a %s", c.Kind, op.Operation), "a run and describe go by the document"})
	}
	fields := fieldsUnder(op.SelectionSet)
	switch root := fields[c.Field]; {
	case len(root) == 0:
		errs = append(errs, misfit("Document", "it does not answer %q; it answers %s: the runner prints the value under the command's Field", c.Field, someNames(sortedKeys(fields))))
	case root[0].Definition != nil:
		typ := root[0].Definition.Type
		if was, now := strings.Count(c.Returns, "["), len(listLevels(typ))/2; c.Returns != "" && was != now {
			errs = append(errs, misfit("Returns", "%s is %s, and the document answers %s (%s): set Returns to that type", c.Returns, levelsText(was), levelsText(now), typ.String()))
		}
	}
	if hooked(g.list.Hooks.Before, c) {
		return softened(errs, "a before hook must change the document or the variables")
	}
	return errs
}

// oneOperation checks that a document a setting holds is one operation: a
// request names none, so the server cannot tell which of two is meant.
func (g *generator) oneOperation(setting, doc string) []error {
	if fault := commandspec.OperationsFault(doc); fault != "" {
		return one(misfit(setting, "%s", fault))
	}
	return nil
}

// alwaysSent checks that every run sends the variable v, which the
// document requires: that the command requires an argument of it, or
// something other than the person gives one. What a value or a lookup
// finds, and what paging sends, only a run knows. An object the schema
// itself requires, whose own argument a hook took out, is left to the field
// flags: a run with any of them works.
func (g *generator) alwaysSent(c *commandspec.Command, v *ast.VariableDefinition) []error {
	do := "take the ! out, or set the argument's Required"
	whole := slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Var == v.Variable && a.Field == "" })
	if op := g.ops[c]; op != nil {
		if a := op.Field.Arguments.ForName(v.Variable); a != nil && a.Type.NonNull && a.DefaultValue == nil {
			if !whole {
				return nil
			}
			do = "set the argument's Required: the API takes no call without it"
		}
	}
	flag := ""
	for _, a := range c.Args {
		if a.Var != v.Variable {
			continue
		}
		if a.Required || a.Source != nil || a.Default != nil && a.SendDefault || a.Global != "" {
			return nil
		}
		if p := c.Paging; p != nil && a.Field == "" && slices.Contains([]string{p.Limit, p.Offset, p.Page}, a.Name) {
			return nil
		}
		if a.Flag != "" && (flag == "" || a.Field == "") {
			flag = a.Flag
		}
	}
	way := "no run sends one"
	if flag != "" {
		way = "a run without --" + flag + " sends none"
	}
	err := misfit("Document", "it needs $%s (%s), and %s: %s", v.Variable, v.Type.String(), way, do)
	if c.Hidden || c.Custom != nil {
		err = softError{err, "Go code must give it"}
	}
	return one(err)
}

// fieldFits checks that an argument's Field is a path the input object of
// its variable has.
func (g *generator) fieldFits(op *ast.OperationDefinition, a *commandspec.Arg) []error {
	v := op.VariableDefinitions.ForName(a.Var)
	if v == nil || a.Field == "" {
		return nil
	}
	t := v.Type
	for _, name := range strings.Split(a.Field, ".") {
		def := g.schema.Types[t.Name()]
		if def == nil || def.Kind == ast.Scalar && !def.BuiltIn {
			return nil // a custom scalar may hold any object
		}
		if def.Kind != ast.InputObject {
			return one(inside("argument "+a.Name+": ", misfit("Field", "%q: %s is no input object", a.Field, t.Name())))
		}
		f := def.Fields.ForName(name)
		if f == nil {
			var has []string
			for _, f := range def.Fields {
				has = append(has, f.Name)
			}
			return one(inside("argument "+a.Name+": ", misfit("Field", "%q: %s has no field %q; it has %s", a.Field, t.Name(), name, someNames(has))))
		}
		t = f.Type
	}
	return nil
}

// levelsText says how many list levels a type has.
func levelsText(n int) string {
	switch n {
	case 0:
		return "one value"
	case 1:
		return "a list"
	}
	return "a list of lists"
}

// giver names what gives an argument a value ("--force", "the value f"),
// or is "" when nothing does.
func giver(a *commandspec.Arg) string {
	switch {
	case a.Source != nil && a.Source.Value != "":
		return "the value " + a.Source.Value
	case a.Source != nil && a.Source.Resolve != "":
		return "the lookup " + a.Source.Resolve
	case a.Flag != "":
		return "--" + a.Flag
	case a.Positional > 0:
		return "the word " + commandspec.EnvName(a.Name)
	case a.Global != "":
		return "--" + a.Global
	case a.Default != nil && a.SendDefault:
		return "its default"
	}
	return ""
}

// argsFit checks each argument: what its settings make it send against its
// GraphQL type, and that a required one can be given.
func (g *generator) argsFit(c *commandspec.Command) []error {
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		return nil // its handler reads its own flags
	}
	var errs []error
	facts := commandspec.FactsOf(g.list, c)
	for _, a := range c.Args {
		for _, err := range append(g.sendsFit(c, a), wayInFits(facts, a)...) {
			errs = append(errs, inside("argument "+a.Name+": ", err))
		}
	}
	return errs
}

// inside puts text before an error, a soft one too.
func inside(text string, err error) error {
	var s softError
	if errors.As(err, &s) {
		return softError{fmt.Errorf("%s%w", text, s.err), s.but}
	}
	return fmt.Errorf("%s%w", text, err)
}

// kindSends is what a flag of each argument kind sends; a kind that is not
// here (json, object) sends what it is given.
var kindSends = map[string]valueKind{
	commandspec.ArgString: kindText, commandspec.ArgEnum: kindText, commandspec.ArgTime: kindText, commandspec.ArgDate: kindText,
	commandspec.ArgInt: kindNumber, commandspec.ArgFloat: kindNumber, commandspec.ArgBool: kindBool,
}

// whatSends is what an argument sends and the setting that makes it so;
// texts are the only texts it can send, when they are known.
func whatSends(a *commandspec.Arg) (setting string, sends valueKind, texts []string) {
	switch {
	case a.File:
		return "File", kindText, nil
	case a.Bool != nil:
		return "Bool", kindText, []string{a.Bool.True, a.Bool.False}
	case a.Invert != nil:
		return "Invert", kindBool, nil
	case a.Kind == commandspec.ArgEnum:
		return "Choices", kindText, a.Choices
	}
	return "Kind " + a.Kind, kindSends[a.Kind], nil
}

// sendsFit checks what an argument sends against its type.
func (g *generator) sendsFit(c *commandspec.Command, a *commandspec.Arg) []error {
	t := g.sentType(c, a)
	if t == nil {
		return nil
	}
	named := g.namedValue("", ast.NamedType(t.Name(), nil), nil)
	setting, sends, texts := whatSends(a)
	says := map[valueKind]string{kindText: "text", kindNumber: "a number", kindBool: "true or false"}[sends]
	if a.File {
		says = "the file's text"
	}
	wrong := named.Kind != kindAny && sends != kindAny && named.Kind != sends ||
		t.Name() == "ID" && sends == kindBool ||
		len(named.Enum) > 0 && (a.File || setting == "Kind "+commandspec.ArgTime || setting == "Kind "+commandspec.ArgDate)
	if wrong {
		return one(misfit(setting, "it sends %s, and the type is %s", says, t.String()))
	}
	if err := g.kindFits(c, a, named, t); err != nil {
		return one(err)
	}
	for _, s := range texts {
		if len(named.Enum) > 0 && !slices.Contains(named.Enum, s) {
			verb := map[string]string{"Bool": "sends", "Choices": "has"}[setting]
			return one(misfit(setting, "it %s %s, which %s does not have; it has %s", verb, strconv.Quote(s), t.Name(), someNames(named.Enum)))
		}
		if len(a.Choices) > 0 && !slices.Contains(a.Choices, s) {
			return one(misfit(setting, "it sends %s, which is none of the argument's Choices: %s", strconv.Quote(s), someNames(a.Choices)))
		}
	}
	if a.List && t.Elem == nil && named.Kind != kindAny || a.List && t.Elem == nil && slices.Contains(builtinScalars, t.Name()) {
		return one(misfit("List", "it sends a list, and the type is %s", t.String()))
	}
	return nil
}

// kindFits checks the kinds whose values may still not be of the type: one
// no value of which is, or an error a note is made of where some are.
func (g *generator) kindFits(c *commandspec.Command, a *commandspec.Arg, named *jqValue, t *ast.Type) error {
	setting, _, _ := whatSends(a)
	plain := named.Kind != kindAny && named.Kind != kindObject || named.Scalar // a built-in scalar or an enum
	switch {
	case setting == "Choices" && len(a.Choices) == 0:
		return misfit("Kind enum", "it has no Choices, so every value is refused")
	case !plain || setting != "Kind "+a.Kind:
	case a.Kind == commandspec.ArgObject:
		err := misfit(setting, "it sends a JSON object, and the type is %s", t.String())
		if hooked(g.list.Hooks.Before, c) || c.Custom != nil {
			return softError{err, "Go code must make a value of that type of it"}
		}
		return err
	case a.Kind == commandspec.ArgFloat && t.Name() == "Int":
		return misfit(setting, "the type is %s, which takes whole numbers; use int", t.String())
	case a.Kind == commandspec.ArgJSON && (t.Elem == nil || a.List && t.Elem.Elem == nil):
		err := misfit(setting, "it sends any JSON value, and the type is %s; use the kind of that type", t.String())
		if hooked(g.list.Hooks.Before, c) || c.Custom != nil {
			return softError{err, "Go code must make a value of that type of it"}
		}
		return err
	case a.Kind == commandspec.ArgJSON && t.Elem.Elem == nil:
		return softError{misfit(setting, "it takes the list as one JSON text, and the type is %s", t.String()), "the server alone checks its items; with List each is checked"}
	case a.Kind == commandspec.ArgFloat && t.Name() == "ID":
		return softError{misfit(setting, "it sends a number, and the type is %s", t.String()), "only text or a whole number is taken; use string"}
	}
	return nil
}

// sentType is the GraphQL type an argument's value must have: the type of
// the document's variable, or of the input field its Field path names; nil
// when the document does not say.
func (g *generator) sentType(c *commandspec.Command, a *commandspec.Arg) *ast.Type {
	op := g.operationOf(c.Document)
	if op == nil {
		return nil
	}
	v := op.VariableDefinitions.ForName(a.Var)
	if v == nil {
		return nil
	}
	if a.Field == "" {
		return v.Type
	}
	return g.inputFieldType(v.Type, strings.Split(a.Field, "."))
}

// inputFieldType is the type of a field path of an input type; nil when the
// type has no such field.
func (g *generator) inputFieldType(t *ast.Type, path []string) *ast.Type {
	for _, name := range path {
		def := g.schema.Types[t.Name()]
		if def == nil || def.Kind != ast.InputObject {
			return nil
		}
		f := def.Fields.ForName(name)
		if f == nil {
			return nil
		}
		t = f.Type
	}
	return t
}

// wayInFits checks that a required argument can be given. A hidden command
// is one only Go code calls (Ctx.Call), which gives the variables itself.
func wayInFits(c *commandspec.CommandFacts, a *commandspec.Arg) []error {
	if s := a.Source; s != nil && s.Value == "" && s.Resolve == "" {
		return one(misfit("Source", "it names no value and no resolver"))
	}
	if !a.Needed() || c.Hidden {
		return nil
	}
	whole := c.Whole(a.Var)
	switch {
	case giver(a) == "":
		if a.Field != "" && whole != nil && giver(whole) != "" || a.Kind == commandspec.ArgObject && commandspec.HasFieldFlags(c, a) {
			return nil
		}
		return one(errors.New("it is required, and nothing can give it: no flag, position, value or default (hide the command, Hidden, when only Go code calls it)"))
	case a.HiddenFlag && a.Positional == 0:
		return one(softError{fmt.Errorf("it is required, and HiddenFlag keeps --%s out of help", a.Flag), "a person cannot know it is needed"})
	}
	return nil
}
