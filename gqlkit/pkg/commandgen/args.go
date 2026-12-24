package commandgen

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// builtinScalarKinds maps GraphQL's built-in scalars to flag kinds. Any
// other scalar is a string unless Config.Scalars gives its kind: nothing
// is read from a scalar's name (the summary hints at each one).
var builtinScalarKinds = map[string]string{
	"String":  commandspec.ArgString,
	"ID":      commandspec.ArgString,
	"Int":     commandspec.ArgInt,
	"Float":   commandspec.ArgFloat,
	"Boolean": commandspec.ArgBool,
}

// builtinScalars are GraphQL's built-in scalar names.
var builtinScalars = []string{"String", "ID", "Int", "Float", "Boolean"}

// wholeArgPlaceholder is replaced by the argument's flag name in
// Config.InputObjects.WholeFlag.
const wholeArgPlaceholder = "<arg>"

// kindOf maps a named GraphQL type to how its flag is parsed, and notes a
// custom scalar with no kind for the hints.
func (g *generator) kindOf(typeName string) string {
	g.customScalar(g.schema.Types[typeName])
	return g.typeKind(typeName)
}

// typeKind is kindOf with no note.
func (g *generator) typeKind(typeName string) string {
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
			return commandspec.ArgJSON
		}
	}
	return commandspec.ArgString
}

// buildArgs turns a root field's arguments into command args. An argument
// FilterArgs drops gets none; dropping a required one with no default
// fails.
func (g *generator) buildArgs(cmd *commandspec.Command, op *Operation) error {
	f := op.Field
	for _, a := range f.Arguments {
		if g.argDropped(op, a) {
			if a.Type.NonNull && a.DefaultValue == nil {
				return fmt.Errorf("%s %s: FilterArgs drops %s, which is required and has no default", op.Kind, op.Name, a.Name)
			}
			continue
		}
		def := g.schema.Types[a.Type.Name()]
		if def != nil && def.Kind == ast.InputObject && a.Type.Elem == nil {
			cmd.Args = append(cmd.Args, g.flattenInput(a, def)...)
		} else {
			arg := g.scalarArg(a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description)
			if def != nil && def.Kind == ast.InputObject {
				arg.Needs = g.needs(def, listLevels(a.Type), 0)
			}
			cmd.Args = append(cmd.Args, arg)
		}
	}
	g.applyPrefixNone(cmd, f.Name)
	return nil
}

// scalarArg builds one argument: a direct argument (field "") or a field of
// an input object (name "input.title", field "title").
func (g *generator) scalarArg(name, varName, field string, t *ast.Type, def *ast.Value, doc string) *commandspec.Arg {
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
	if arg.List && t.Elem.Elem != nil {
		// A list of lists: each use of the flag gives one inner list as JSON.
		if d := g.schema.Types[named]; d == nil || d.Kind != ast.InputObject {
			arg.Items = &commandspec.InputField{Name: name, Type: strings.Trim(t.String(), "[]!"), Kind: arg.Kind, Choices: enumValues(d)}
		}
		arg.Kind = commandspec.ArgJSON
	} else {
		arg.Choices = enumValues(g.schema.Types[named])
	}
	if def != nil {
		v := commandspec.PlainValue(def)
		arg.Default, g.defaults[arg] = v, v
	}
	flagBase := name
	if field != "" && g.cfg.InputObjects.Prefix {
		flagBase = strings.ReplaceAll(name, ".", "-")
	} else if field != "" {
		flagBase = path.Ext("." + name)[1:]
	}
	arg.Flag = g.flagName(flagBase)
	if strings.Trim(arg.Flag, "-") == "" {
		// A name of underscores only ("_") has no words: the flag is the
		// name itself, so the argument can still be given.
		arg.Flag = strings.ReplaceAll(name, ".", "-")
	}
	return arg
}

// enumValues are an enum type's values; nil for any other type.
func enumValues(d *ast.Definition) []string {
	if d == nil || d.Kind != ast.Enum {
		return nil
	}
	var out []string
	for _, v := range d.EnumValues {
		out = append(out, v.Name)
	}
	return out
}

// flagName renders a dotted or camel name as a flag with Naming.Flag (each
// dash-separated part), else in kebab case.
func (g *generator) flagName(name string) string {
	render := g.cfg.Naming.Flag
	if render == nil {
		render = commandspec.Kebab
	}
	var parts []string
	for _, p := range strings.Split(strings.ReplaceAll(name, ".", "-"), "-") {
		// A part of underscores only ("_") has no words.
		if p = render(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "-")
}

// inputLevels is how many levels of an input object become flags.
func (g *generator) inputLevels() int {
	if f := g.cfg.InputObjects.Flatten; f != nil {
		return *f
	}
	return DefaultFlatten
}

// flattenInput turns an input-object argument into a whole-object flag plus
// one flag per field, down to Config.InputObjects.Flatten levels (0: the
// whole-object flag alone).
func (g *generator) flattenInput(a *ast.ArgumentDefinition, def *ast.Definition) []*commandspec.Arg {
	whole := g.scalarArg(a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description)
	whole.Kind = commandspec.ArgObject
	whole.Choices = nil
	base := g.flagName(a.Name)
	if strings.Trim(base, "-") == "" {
		base = a.Name // "_": see scalarArg
	}
	whole.Flag = strings.ReplaceAll(cmp.Or(g.cfg.InputObjects.WholeFlag, DefaultWholeFlag), wholeArgPlaceholder, base)
	if whole.Doc == "" {
		whole.Doc = wholeDoc(def.Name) + overridesDoc
	}
	var out []*commandspec.Arg
	if g.inputLevels() > 0 {
		out = g.inputFields(a.Name, a.Name, "", def, 1, a.Type.NonNull && a.DefaultValue == nil)
	}
	// The object must be sent: a required field flag already says so,
	// else the whole flag is marked (this flag or its field flags).
	whole.Required = whole.Required && !slices.ContainsFunc(out, func(f *commandspec.Arg) bool { return f.Required })
	whole.Needs = g.needs(def, "", g.inputLevels())
	return append(out, whole)
}

// wholeDoc is the description of a whole-object flag whose argument has
// none in the schema, and overridesDoc what follows it while the object
// has field flags (wholeDocs).
func wholeDoc(typeName string) string { return "The whole " + typeName }

const overridesDoc = "; field flags override its fields"

// wholeDocs drops overridesDoc from a whole-object flag with no field
// flags beside it: Flatten 0, an object of objects only, a secret object
// (secretObjects), or field flags a hook took away.
func (g *generator) wholeDocs(c *commandspec.Command) {
	facts := commandspec.FactsOf(g.list, c)
	for _, w := range c.Args {
		if generated := wholeDoc(commandspec.NamedType(w.Type)); w.Kind == commandspec.ArgObject && w.Doc == generated+overridesDoc && !commandspec.HasFieldFlags(facts, w) {
			w.Doc = generated
		}
	}
}

// secretObjects settles a whole input object a hook marked secret
// (c.Whole("input").Secret = true): it comes only from --<flag>-stdin or a
// prompt, so its field flags, which would put its fields on the command
// line, are dropped (with a note), and its required fields join Needs.
func (g *generator) secretObjects(c *commandspec.Command) {
	for _, w := range c.Args {
		if !w.Secret || w.Kind != commandspec.ArgObject || w.Field != "" {
			continue
		}
		var dropped []string
		for _, a := range c.Args {
			if a.Var != w.Var || a.Field == "" {
				continue
			}
			if a.Required || strings.HasSuffix(a.Type, "!") && a.Default == nil {
				// Required, or required once its optional object is given.
				w.Needs = append(w.Needs, a.Field)
			}
			if a.Required {
				a.Required, w.Required = false, true
			}
			if a.Flag != "" {
				dropped = append(dropped, "--"+a.Flag)
				a.Flag, a.Short, a.Secret = "", "", false
			}
		}
		slices.Sort(w.Needs)
		w.Needs = slices.Compact(w.Needs)
		if len(dropped) > 0 {
			g.pending = append(g.pending, pendingNote{field: c.Field, text: fmt.Sprintf("%s is secret: its field flags %s are dropped; it is read only from --%s-stdin", w.Name, strings.Join(dropped, ", "), w.Flag)})
		}
	}
}

// dropSentNeeds takes out of a whole object's Needs the objects that a
// required field flag below them already sends: with Flatten 2,
// --input-from-name is required, so input.from is always sent and is no
// field only the JSON gives. It runs after the hooks, which may have
// dropped or freed a field flag.
func dropSentNeeds(c *commandspec.Command) {
	for _, w := range c.Args {
		if w.Field != "" || len(w.Needs) == 0 {
			continue
		}
		w.Needs = slices.DeleteFunc(w.Needs, func(n string) bool {
			return slices.ContainsFunc(c.Args, func(f *commandspec.Arg) bool {
				return f.Var == w.Var && f.Required && f.Flag != "" && strings.HasPrefix(f.Field, n+".")
			})
		})
		if len(w.Needs) == 0 {
			w.Needs = nil
		}
	}
}

// neededFields are the required fields of an input object that no flag of
// their own gives (Arg.Needs), as paths under prefix: dotted, with [] for
// each list level (phones[].number). An object or a list of objects is
// listed when it is required and walked for its own required fields; a
// field under an optional object or a list item is listed too, checked
// wherever its parent is sent. A scalar at level <= flagLevels has its own
// flag, marked required, unless an optional object or a list is above it
// (optional).
func (g *generator) neededFields(def *ast.Definition, prefix string, level, flagLevels int, optional bool, w *inputWalk) []commandspec.DeepField {
	leave, again, ok := w.enter(def, level > flagLevels)
	if !ok {
		return nil
	}
	defer leave()
	var out []commandspec.DeepField
	for _, fl := range def.Fields {
		p := strings.TrimPrefix(prefix+"."+fl.Name, ".")
		required := fl.Type.NonNull && fl.DefaultValue == nil
		fd := g.schema.Types[fl.Type.Name()]
		object := fd != nil && fd.Kind == ast.InputObject
		if required && (object || level > flagLevels || optional) { // else its own flag gives it, marked required
			field := def.Name + "." + fl.Name
			if !object && level <= flagLevels {
				field = p // it has a flag: the same one deeper down is another matter
			}
			out = append(out, commandspec.DeepField{Path: p, Field: field, Again: again})
		}
		if object {
			lists := listLevels(fl.Type)
			out = append(out, g.neededFields(fd, p+lists, level+1, flagLevels, optional || !required || lists != "", w)...)
		}
	}
	return out
}

// inputFields are the flags of an input object's fields, down to the levels
// that become flags. parentRequired says the object is always sent by the
// person: it is non-null and has no default, as every object above it.
func (g *generator) inputFields(varName, prefix, fieldPrefix string, def *ast.Definition, level int, parentRequired bool) []*commandspec.Arg {
	var out []*commandspec.Arg
	for _, fl := range def.Fields {
		name := prefix + "." + fl.Name
		field := fl.Name
		if fieldPrefix != "" {
			field = fieldPrefix + "." + fl.Name
		}
		fd := g.schema.Types[fl.Type.Name()]
		if fd != nil && fd.Kind == ast.InputObject {
			if fl.Type.Elem == nil && level < g.inputLevels() {
				out = append(out, g.inputFields(varName, name, field, fd, level+1, parentRequired && fl.Type.NonNull && fl.DefaultValue == nil)...)
			}
			continue // deeper objects and lists of objects: only through the whole flag
		}
		arg := g.scalarArg(name, varName, field, fl.Type, fl.DefaultValue, fl.Description)
		arg.Required = arg.Required && parentRequired
		out = append(out, arg)
	}
	return out
}

// applyPrefixNone names flattened field flags after the field alone when
// Config.InputObjects.Prefix is off. A field flag that would clash with
// another flag of the command or a value's flag keeps its argument as a
// prefix (--filter-limit), and the generator says so in its notes
// (Output.Notes), naming the clash. A translation flag's name is no clash:
// the API's argument keeps it (checkFlags).
func (g *generator) applyPrefixNone(cmd *commandspec.Command, field string) {
	if g.cfg.InputObjects.Prefix {
		return
	}
	owners := map[string][]string{}
	for _, a := range cmd.Args {
		if a.Flag != "" {
			owners[a.Flag] = append(owners[a.Flag], "argument "+a.Name)
		}
	}
	for _, v := range cmd.Values {
		if val := g.list.Values[v]; val != nil && val.Flag != nil && *val.Flag != "" {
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
		if len(with) == 0 {
			continue
		}
		short := a.Flag
		a.Flag = g.flagName(strings.ReplaceAll(a.Name, ".", "-"))
		g.pending = append(g.pending, pendingNote{field: field, text: fmt.Sprintf("--%s (%s) clashes with %s; named --%s", short, a.Name, strings.Join(with, " and "), a.Flag)})
	}
}

// pagedArgs settles the arguments the runner pages with. The page-size
// argument whose own flag would be --limit is filled by the runner's: one
// flag, page size and stop (unless the app turns the runner's --limit off,
// or the command drops it with NoFlags). A required one starts at the first page when
// it is not given, as --all does, so nobody has to type --page 1.
func (g *generator) pagedArgs(cmd *commandspec.Command) error {
	p := cmd.Paging
	if p == nil {
		return nil
	}
	size := g.list.Paging.PageSize
	if p.Max > 0 {
		size = min(size, p.Max)
	}
	first := map[string]int{p.Limit: size, p.Offset: 0, p.Page: p.FirstPage()}
	delete(first, "") // a part the style does not have
	// The runner's --limit fills the page size only where the runner
	// mounts it on the command (commandspec.MountFlags: Config.Flags keeps
	// it on and NoFlags does not drop it); else the argument keeps its own
	// flag. The argument's own --limit is still there: the runner's goes
	// beside it (Mounted under the clash name, or Refused).
	limitOn := false
	for _, f := range commandspec.MountFlags(commandspec.MountInput{List: g.list, Command: cmd, Flags: g.cfg.Flags, ClashPrefix: g.cfg.ClashPrefix}).Flags {
		if f.Key == commandspec.FlagLimit {
			limitOn = f.Mounted || f.Refused
		}
	}
	for _, a := range cmd.Args {
		if limitOn && a.Name == p.Limit && a.Flag == commandspec.FlagLimit && a.Kind == commandspec.ArgInt && !a.List && a.Source == nil && a.Positional == 0 {
			if err := limitTaken(cmd, a); err != nil {
				return err
			}
			a.Flag, a.Global = "", commandspec.FlagLimit
		}
		if start, ok := first[a.Name]; ok && a.Needed() && a.Kind == commandspec.ArgInt {
			a.Default, a.SendDefault = start, true
		}
	}
	return nil
}

// customScalar records an argument type that is a custom scalar with no
// Config.Scalars kind, for the hints.
func (g *generator) customScalar(def *ast.Definition) {
	if def != nil && def.Kind == ast.Scalar && !slices.Contains(builtinScalars, def.Name) {
		if _, ok := g.cfg.Scalars[def.Name]; !ok {
			g.scalarsSeen[def.Name] = true
		}
	}
}

// maxInputPaths caps the paths a walk over the fields of nested input
// objects gives (Arg.Needs, the secret-field hints): types that reach one
// type twice give 2^depth paths, and a schema can nest them deep. Past it
// the server checks the rest, and the hints stop.
const maxInputPaths = 64

// maxInputVisits caps the objects such a walk enters.
const maxInputVisits = 1024

// inputWalk is a walk over nested input objects. A type that holds itself is
// not entered again inside itself, but for one entered where its fields have
// flags of their own: the same field deeper down is only in the JSON.
type inputWalk struct {
	visits int
	// on counts how often each type is on the way, ends are those not to
	// enter again, again how many on the way were entered before.
	on    map[string]int
	ends  map[string]bool
	again int
}

func newInputWalk() *inputWalk { return &inputWalk{on: map[string]int{}, ends: map[string]bool{}} }

// enter goes into def, until leave; last says that its fields have no flags.
// again reports whether a type on the way was entered before.
func (w *inputWalk) enter(def *ast.Definition, last bool) (leave func(), again, ok bool) {
	if w.ends[def.Name] || w.visits >= maxInputVisits {
		return nil, false, false
	}
	w.visits++
	repeats := w.on[def.Name] > 0
	w.on[def.Name]++
	w.ends[def.Name] = last
	if repeats {
		w.again++
	}
	return func() {
		w.on[def.Name]--
		delete(w.ends, def.Name)
		if repeats {
			w.again--
		}
	}, w.again > 0, true
}

// listLevels is [] for each list level of a type, as a Needs path has it.
func listLevels(t *ast.Type) string {
	s := ""
	for ; t.Elem != nil; t = t.Elem {
		s += "[]"
	}
	return s
}

// needs is Arg.Needs of an argument of input object def, at most
// maxInputPaths paths; lists are the list levels around it (listLevels).
func (g *generator) needs(def *ast.Definition, lists string, flagLevels int) []string {
	out := commandspec.NearestFields(g.neededFields(def, lists, 1, flagLevels, false, newInputWalk()), maxInputPaths)
	slices.Sort(out)
	return out
}
