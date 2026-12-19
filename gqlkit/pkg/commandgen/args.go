package commandgen

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// builtinScalarKinds maps the built-in and common scalars to flag kinds.
// Any other scalar is a string unless schema.scalars says otherwise.
var builtinScalarKinds = map[string]string{
	"String":   commandspec.ArgString,
	"ID":       commandspec.ArgString,
	"Int":      commandspec.ArgInt,
	"Int32":    commandspec.ArgInt,
	"Int64":    commandspec.ArgInt,
	"Float":    commandspec.ArgFloat,
	"Float32":  commandspec.ArgFloat,
	"Float64":  commandspec.ArgFloat,
	"Boolean":  commandspec.ArgBool,
	"Time":     commandspec.ArgTime,
	"DateTime": commandspec.ArgTime,
	"JSON":     commandspec.ArgJSON,
}

// wholeArgPlaceholder is replaced by the argument's flag name in
// flags.inputObjects.wholeFlag.
const wholeArgPlaceholder = "<arg>"

// kindOf maps a named GraphQL type to how its flag is parsed.
func (g *generator) kindOf(typeName string) string {
	if k, ok := g.cfg.Schema.Scalars[typeName]; ok {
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
			return commandspec.ArgJSON
		}
	}
	return commandspec.ArgString
}

// argConfig is commands.<field>.args.<name>, or nil.
func (g *generator) argConfig(field, name string) *commandspec.ArgConfig {
	if cc := g.cfg.Commands.Fields[field]; cc != nil {
		return cc.Args[name]
	}
	return nil
}

// binding returns the value or resolver that fills an argument, if any:
// the per-command setting wins over arguments.<name>.
func (g *generator) binding(field, name string) (value string, resolve *commandspec.Resolve, key string, flagOverride bool) {
	if ac := g.argConfig(field, name); ac != nil && (ac.Value != "" || ac.Resolve != nil) {
		fo := ac.FlagOverride == nil || *ac.FlagOverride
		if ac.Resolve != nil && ac.Resolve.Cache == "" {
			ac.Resolve.Cache = commandspec.CacheRun
		}
		return ac.Value, ac.Resolve, field + "." + name, fo
	}
	if b := g.cfg.Arguments[name]; b != nil {
		return b.Value, b.Resolve, name, commandspec.IsTrue(b.FlagOverride)
	}
	return "", nil, "", false
}

// buildArgs turns a root field's arguments into command args.
func (g *generator) buildArgs(cmd *commandspec.Command, f *ast.FieldDefinition) error {
	values := map[string]bool{}
	for _, a := range f.Arguments {
		value, resolve, key, flagOverride := g.binding(f.Name, a.Name)
		switch {
		case value != "":
			arg := g.scalarArg(f.Name, a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description)
			arg.Flag, arg.Short = "", ""
			arg.Source = &commandspec.ArgSource{Value: value}
			cmd.Args = append(cmd.Args, arg)
			values[value] = true
		case resolve != nil:
			arg := g.scalarArg(f.Name, a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description)
			arg.Source = &commandspec.ArgSource{Resolve: key}
			if flagOverride {
				arg.HiddenFlag = true
			} else {
				arg.Flag, arg.Short = "", ""
			}
			cmd.Args = append(cmd.Args, arg)
			for _, u := range resolve.Uses {
				values[u] = true
			}
			g.list.Arguments[key] = &commandspec.ListBinding{Resolve: resolve, FlagOverride: flagOverride}
		default:
			def := g.schema.Types[a.Type.Name()]
			if def != nil && def.Kind == ast.InputObject && a.Type.Elem == nil && *g.cfg.Flags.InputObjects.Flatten > 0 {
				cmd.Args = append(cmd.Args, g.flattenInput(f.Name, a, def)...)
			} else {
				cmd.Args = append(cmd.Args, g.scalarArg(f.Name, a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description))
			}
		}
	}
	for v := range values {
		cmd.Values = append(cmd.Values, v)
	}
	slices.Sort(cmd.Values)

	if err := g.applyPositional(cmd, f.Name); err != nil {
		return err
	}
	if err := g.applySecrets(cmd, f.Name); err != nil {
		return err
	}
	g.applyPrefixNone(cmd, f.Name)
	for _, a := range cmd.Args {
		if a.Flag == commandspec.FlagLimit && a.Kind == commandspec.ArgInt && !a.List {
			a.Flag, a.Short, a.Global = "", "", commandspec.FlagLimit
		}
	}
	return g.checkFlags(cmd)
}

// scalarArg builds one argument: a direct argument (field "") or a field of
// an input object (name "input.title", field "title").
func (g *generator) scalarArg(opField, name, varName, field string, t *ast.Type, def *ast.Value, doc string) *commandspec.Arg {
	named := t.Name()
	arg := &commandspec.Arg{
		Name:     name,
		Var:      varName,
		Field:    field,
		Type:     t.String(),
		Kind:     g.kindOf(named),
		List:     t.Elem != nil,
		Required: t.NonNull && def == nil,
		Doc:      strings.TrimSpace(doc),
	}
	if d := g.schema.Types[named]; d != nil && d.Kind == ast.Enum {
		for _, v := range d.EnumValues {
			arg.Choices = append(arg.Choices, v.Name)
		}
	}
	if def != nil {
		if v, err := def.Value(nil); err == nil {
			arg.Default = v
		}
	}
	flagBase := name
	if field != "" && g.cfg.Flags.InputObjects.Prefix == commandspec.PrefixArg {
		flagBase = strings.ReplaceAll(name, ".", "-")
	} else if field != "" {
		flagBase = path.Ext("." + name)[1:]
	}
	arg.Flag = flagName(flagBase, g.cfg.Flags.Case)
	if ac := g.argConfig(opField, name); ac != nil {
		if ac.Flag != "" {
			arg.Flag = ac.Flag
		}
		arg.Short = ac.Short
		if ac.Default != nil {
			arg.Default, arg.SendDefault = ac.Default, true
		}
		if len(ac.Choices) > 0 {
			arg.Choices = ac.Choices
		}
		arg.File = ac.File
		arg.Bool = ac.Bool
		arg.Invert = ac.Invert
		if ac.Bool != nil {
			arg.Flag = ac.Bool.Flag
		}
		if ac.Invert != nil {
			arg.Flag = ac.Invert.Flag
		}
		if ac.Doc != "" {
			arg.Doc = ac.Doc
		}
		arg.Secret = ac.Secret
	}
	return arg
}

// flagName renders a dotted or camel name as a flag in the configured case.
func flagName(name, flagCase string) string {
	parts := strings.Split(strings.ReplaceAll(name, ".", "-"), "-")
	for i, p := range parts {
		parts[i] = commandspec.FlagName(p, flagCase)
	}
	if flagCase == commandspec.CaseCamel {
		return commandspec.LowerCamel(strings.Join(parts, "-"))
	}
	return strings.Join(parts, "-")
}

// flattenInput turns an input-object argument into a whole-object flag plus
// one flag per field, down to flags.inputObjects.flatten levels.
func (g *generator) flattenInput(opField string, a *ast.ArgumentDefinition, def *ast.Definition) []*commandspec.Arg {
	whole := g.scalarArg(opField, a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description)
	whole.Kind = commandspec.ArgObject
	whole.Choices = nil
	whole.Required = false // field flags may supply it; the runner checks the result
	whole.Flag = strings.ReplaceAll(g.cfg.Flags.InputObjects.WholeFlag, wholeArgPlaceholder, flagName(a.Name, g.cfg.Flags.Case))
	if whole.Doc == "" {
		whole.Doc = "The whole " + def.Name + "; field flags override its fields"
	}
	out := g.inputFields(opField, a.Name, a.Name, "", def, 1, a.Type.NonNull)
	return append(out, whole)
}

func (g *generator) inputFields(opField, varName, prefix, fieldPrefix string, def *ast.Definition, level int, parentRequired bool) []*commandspec.Arg {
	var out []*commandspec.Arg
	for _, fl := range def.Fields {
		name := prefix + "." + fl.Name
		field := fl.Name
		if fieldPrefix != "" {
			field = fieldPrefix + "." + fl.Name
		}
		fd := g.schema.Types[fl.Type.Name()]
		if fd != nil && fd.Kind == ast.InputObject {
			if fl.Type.Elem == nil && level < *g.cfg.Flags.InputObjects.Flatten {
				out = append(out, g.inputFields(opField, varName, name, field, fd, level+1, parentRequired && fl.Type.NonNull)...)
			}
			continue // deeper objects and lists of objects: only through the whole flag
		}
		arg := g.scalarArg(opField, name, varName, field, fl.Type, fl.DefaultValue, fl.Description)
		arg.Required = arg.Required && parentRequired
		out = append(out, arg)
	}
	return out
}

// applyPositional marks commands.<field>.positional arguments: they take no
// flag; "name..." is a variadic list and must be last.
func (g *generator) applyPositional(cmd *commandspec.Command, field string) error {
	cc := g.cfg.Commands.Fields[field]
	if cc == nil {
		return nil
	}
	for i, p := range cc.Positional {
		variadic := strings.HasSuffix(p, "...")
		name := strings.TrimSuffix(p, "...")
		arg := findArg(cmd.Args, name)
		if arg == nil || arg.Kind == commandspec.ArgObject || arg.Source != nil {
			return fmt.Errorf("commands.%s.positional: %q is not an argument that takes a flag", field, name)
		}
		if variadic && (i != len(cc.Positional)-1 || !arg.List) {
			return fmt.Errorf("commands.%s.positional: %q... must be a list and the last positional", field, name)
		}
		arg.Positional, arg.Variadic = i+1, variadic
		arg.Flag, arg.Short = "", ""
	}
	return nil
}

// applySecrets marks secret arguments from secrets.args globs and checks
// every secret is a single string that is not positional.
func (g *generator) applySecrets(cmd *commandspec.Command, field string) error {
	for _, a := range cmd.Args {
		explicit := a.Secret
		if !explicit {
			for _, glob := range g.cfg.Secrets.Args {
				if ok, _ := path.Match(glob, field+"."+a.Name); ok {
					a.Secret = a.Kind == commandspec.ArgString && !a.List && a.Positional == 0 && a.Source == nil
				}
			}
			continue
		}
		if a.Positional > 0 {
			return fmt.Errorf("commands.%s.args.%s: a secret cannot be positional (a secret never comes from argv)", field, a.Name)
		}
		if a.Kind != commandspec.ArgString || a.List {
			return fmt.Errorf("commands.%s.args.%s: only a single string argument can be secret", field, a.Name)
		}
	}
	return nil
}

// applyPrefixNone names flattened field flags after the field alone when
// flags.inputObjects.prefix is "none". A field flag that would clash with
// another flag of the command, a value's flag or a global flag keeps its
// argument as a prefix (--filter-limit), and the generator says so in its
// notes (Output.Notes), naming the clash.
func (g *generator) applyPrefixNone(cmd *commandspec.Command, field string) {
	if g.cfg.Flags.InputObjects.Prefix != commandspec.PrefixNone {
		return
	}
	owners := map[string][]string{}
	for _, a := range cmd.Args {
		if a.Flag != "" {
			owners[a.Flag] = append(owners[a.Flag], "argument "+a.Name)
		}
	}
	for _, v := range cmd.Values {
		if val := g.cfg.Values[v]; val != nil && *val.Flag != "" {
			owners[*val.Flag] = append(owners[*val.Flag], "value "+v)
		}
	}
	for _, a := range cmd.Args {
		if a.Field == "" || a.Flag == "" {
			continue
		}
		var with []string
		for _, o := range owners[a.Flag] {
			if o != "argument "+a.Name {
				with = append(with, o)
			}
		}
		if isGlobalFlag(a.Flag) {
			with = append(with, "the global --"+a.Flag)
		}
		if len(with) == 0 {
			continue
		}
		short := a.Flag
		a.Flag = flagName(strings.ReplaceAll(a.Name, ".", "-"), g.cfg.Flags.Case)
		g.pending = append(g.pending, pendingNote{field: field, text: fmt.Sprintf("--%s (%s) clashes with %s; named --%s", short, a.Name, strings.Join(with, " and "), a.Flag)})
	}
}

// checkFlags fails on two flags with one name, or a flag that hides a global.
func (g *generator) checkFlags(cmd *commandspec.Command) error {
	who := cmd.Kind + " " + cmd.Field
	seen := map[string]string{}
	add := func(flag, owner string) error {
		if flag == "" {
			return nil
		}
		if isGlobalFlag(flag) {
			return fmt.Errorf("%s: flag --%s of %s clashes with a global flag; rename it with commands.%s.args.<arg>.flag", who, flag, owner, cmd.Field)
		}
		if prev, ok := seen[flag]; ok {
			return fmt.Errorf("%s: flag --%s is used by both %s and %s; rename one with commands.%s.args.<arg>.flag", who, flag, prev, owner, cmd.Field)
		}
		seen[flag] = owner
		return nil
	}
	for _, v := range cmd.Values {
		if val := g.cfg.Values[v]; val != nil {
			if err := add(*val.Flag, "value "+v); err != nil {
				return err
			}
		}
	}
	for _, a := range cmd.Args {
		if a.HiddenFlag {
			if _, ok := seen[a.Flag]; ok {
				a.Flag, a.HiddenFlag = "", false // a value already owns the name; the override flag is dropped
				continue
			}
		}
		if err := add(a.Flag, "argument "+a.Name); err != nil {
			return err
		}
		if a.Secret {
			if err := add(a.Flag+"-stdin", "argument "+a.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func isGlobalFlag(f string) bool {
	return slices.Contains(commandspec.GlobalFlagValues, f) || f == commandspec.FlagHelp
}

func findArg(args []*commandspec.Arg, name string) *commandspec.Arg {
	for _, a := range args {
		if a.Name == name && a.Kind != commandspec.ArgObject {
			return a
		}
	}
	return nil
}
