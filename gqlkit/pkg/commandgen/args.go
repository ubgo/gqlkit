package commandgen

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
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
			cmd.Args = append(cmd.Args, g.scalarArg(a.Name, a.Name, "", a.Type, a.DefaultValue, a.Description))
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
		arg.Kind = commandspec.ArgJSON
	} else if d := g.schema.Types[named]; d != nil && d.Kind == ast.Enum {
		for _, v := range d.EnumValues {
			arg.Choices = append(arg.Choices, v.Name)
		}
	}
	if def != nil {
		if v, err := def.Value(nil); err == nil {
			arg.Default, g.defaults[arg] = v, v
		}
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
		out = g.inputFields(a.Name, a.Name, "", def, 1, a.Type.NonNull)
	}
	// The object must be sent: a required field flag already says so,
	// else the whole flag is marked (this flag or its field flags).
	whole.Required = whole.Required && !slices.ContainsFunc(out, func(f *commandspec.Arg) bool { return f.Required })
	whole.Needs, whole.NonNullItems = g.needs(def, g.inputLevels()), g.nonNullItems(def)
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
func wholeDocs(c *commandspec.Command) {
	for _, w := range c.Args {
		if generated := wholeDoc(commandspec.NamedType(w.Type)); w.Kind == commandspec.ArgObject && w.Doc == generated+overridesDoc && !commandspec.HasFieldFlags(c, w) {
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
// (optional). seen stops a type that holds itself; w caps the paths
// (maxInputPaths) and the walk (maxInputVisits).
func (g *generator) neededFields(def *ast.Definition, prefix string, level, flagLevels int, optional bool, seen map[string]bool, w *needsWalk) []string {
	if seen[def.Name] || w.left <= 0 || w.visits <= 0 {
		return nil
	}
	w.visits--
	seen[def.Name] = true
	defer delete(seen, def.Name)
	var out []string
	for _, fl := range def.Fields {
		if w.left <= 0 {
			break
		}
		p := fl.Name
		if prefix != "" {
			p = prefix + "." + fl.Name
		}
		required := fl.Type.NonNull && fl.DefaultValue == nil
		fd := g.schema.Types[fl.Type.Name()]
		object := fd != nil && fd.Kind == ast.InputObject
		switch {
		case !object && !required:
		case !object && level <= flagLevels && !optional:
			// Its own flag gives it, marked required.
		case !object:
			out = append(out, p)
			w.left--
		default:
			if required {
				out = append(out, p)
				w.left--
			}
			lists := 0
			for t := fl.Type; t.Elem != nil; t = t.Elem {
				lists++
			}
			out = append(out, g.neededFields(fd, p+strings.Repeat("[]", lists), level+1, flagLevels, optional || !required || lists > 0, seen, w)...)
		}
	}
	slices.Sort(out)
	return out
}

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
				out = append(out, g.inputFields(varName, name, field, fd, level+1, parentRequired && fl.Type.NonNull)...)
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

// checkFlags makes every flag name of a command unique:
//   - a name a hook set (Arg.Flag changed after generation, or on an
//     argument a hook added) is never renamed: when it clashes with any
//     other flag of the command (an argument's, a secret's -stdin, a
//     value's, cobra's --help), generation fails naming both;
//   - --help is cobra's: an argument whose generated flag would be --help
//     is named --arg-help;
//   - a translation flag's name (--limit, --output, --all...) stays the
//     API argument's, sent as given: the runner then adds no flag of that
//     name to the command (it uses the clash prefix, --cli-output, where
//     it still needs one), and a note names the command and the flag; the
//     names and the prefix are the app's (Config.Flags, ClashPrefix);
//   - two generated flags with one name (user_id and userId both give
//     --user-id, or an argument and a value's flag): the later one is
//     named after the argument's own name (--user_id), else numbered,
//     with a note.
func (g *generator) checkFlags(cmd *commandspec.Command) error {
	seen, err := g.hookFlags(cmd)
	if err != nil {
		return err
	}
	note := func(text string) { g.pending = append(g.pending, pendingNote{field: cmd.Field, text: text}) }
	free := func(a *commandspec.Arg, flag string) bool {
		if flag == "" || seen[flag] {
			return false
		}
		return !a.Secret || !seen[flag+"-stdin"]
	}
	for _, a := range cmd.Args {
		if a.Flag == "" {
			continue
		}
		want := a.Flag
		if !g.byHook(a) && !free(a, want) {
			candidates := []string{strings.ReplaceAll(a.Name, ".", "-"), "arg-" + want}
			for i := 2; i < len(cmd.Args)+3; i++ {
				candidates = append(candidates, fmt.Sprintf("%s-%d", want, i))
			}
			for _, c := range candidates {
				if free(a, c) {
					a.Flag = c
					break
				}
			}
			why := "another flag of the command"
			if want == commandspec.FlagHelp {
				why = "cobra's --help"
			}
			note(fmt.Sprintf("--%s (argument %s) clashes with %s; named --%s (set its Flag in a hook to choose)", want, a.Name, why, a.Flag))
		}
		seen[a.Flag] = true
		if a.Secret {
			seen[a.Flag+"-stdin"] = true
		}
		if g.isTranslationName(a.Flag) {
			note(fmt.Sprintf("--%s is the API's argument %s, sent as given; the runner adds no --%s here (where it needs one, it is --%s%s)", a.Flag, a.Name, a.Flag, g.clashPrefix(), a.Flag))
		}
	}
	return nil
}

// byHook reports whether a hook named the argument's flag: it changed
// the name the generator gave, or added the argument.
func (g *generator) byHook(a *commandspec.Arg) bool {
	gen, ok := g.flags[a]
	return a.Flag != "" && (!ok || gen != a.Flag)
}

// hookFlags drops the flag of an argument a lookup fills from a value of
// the same name, and fails when a flag a hook named clashes with another
// flag of the command, naming both. It returns the names taken so far:
// cobra's --help, the values' flags and the hook-named flags.
func (g *generator) hookFlags(cmd *commandspec.Command) (map[string]bool, error) {
	seen := map[string]bool{commandspec.FlagHelp: true}
	owners := map[string][]string{commandspec.FlagHelp: {"cobra's --help"}}
	ofValue := map[string]bool{}
	for _, v := range cmd.Values {
		if val := g.list.Values[v]; val != nil && val.Flag != nil && *val.Flag != "" {
			seen[*val.Flag], ofValue[*val.Flag] = true, true
			owners[*val.Flag] = append(owners[*val.Flag], "value "+v)
		}
	}
	for _, a := range cmd.Args {
		if a.Flag != "" && a.HiddenFlag && a.Source != nil && ofValue[a.Flag] {
			// The value a lookup starts from has the name: the flag that
			// would override the lookup's answer is dropped.
			a.Flag, a.HiddenFlag = "", false
		}
	}
	hooked := map[string]bool{}
	for _, a := range cmd.Args {
		if a.Flag == "" {
			continue
		}
		owners[a.Flag] = append(owners[a.Flag], "argument "+a.Name)
		if a.Secret {
			owners[a.Flag+"-stdin"] = append(owners[a.Flag+"-stdin"], "argument "+a.Name+" (--"+a.Flag+"-stdin)")
		}
		if g.byHook(a) {
			hooked[a.Flag] = true
			if a.Secret {
				hooked[a.Flag+"-stdin"] = true
			}
		}
	}
	var errs []string
	for _, n := range slices.Sorted(maps.Keys(hooked)) {
		seen[n] = true
		if len(owners[n]) > 1 {
			errs = append(errs, fmt.Sprintf("command %s: --%s is given by both %s; a flag name a hook sets is never renamed: give one another Flag in a hook", cmd.Name, n, strings.Join(owners[n], " and ")))
		}
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "\n"))
	}
	return seen, nil
}

// isTranslationName reports whether f is the name of a translation flag
// as the app mounts it (Config.Flags: a renamed flag has its new name, one
// turned off has none).
func (g *generator) isTranslationName(f string) bool {
	for _, key := range commandspec.GlobalFlagValues {
		if name, _, on := commandspec.FlagFor(g.cfg.Flags, key); on && name == f {
			return true
		}
	}
	return false
}

// clashPrefix is Config.ClashPrefix or its default.
func (g *generator) clashPrefix() string {
	if g.cfg.ClashPrefix != "" {
		return g.cfg.ClashPrefix
	}
	return commandspec.ClashPrefix
}

// pagedArgs settles the arguments the runner pages with. The page-size
// argument whose own flag would be --limit is filled by the runner's: one
// flag, page size and stop (unless the app turns the runner's --limit off,
// or the command drops it with NoFlags). A required one starts at the first page when
// it is not given, as --all does, so nobody has to type --page 1.
func (g *generator) pagedArgs(cmd *commandspec.Command) {
	p := cmd.Paging
	if p == nil {
		return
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
			a.Flag, a.Short, a.Global = "", "", commandspec.FlagLimit
		}
		if start, ok := first[a.Name]; ok && a.Needed() && a.Kind == commandspec.ArgInt {
			a.Default, a.SendDefault = start, true
		}
	}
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

// maxInputPaths caps a walk over the fields of nested input objects
// (Arg.Needs, the secret-field hints): types that reach one type twice
// give 2^depth paths, and a schema can nest them deep. Past it the server
// checks the rest, and the hints stop.
const maxInputPaths = 64

// maxInputVisits caps the objects the Arg.Needs walk enters: optional
// objects that reach one type twice add no path of their own, so the path
// cap alone would not stop them.
const maxInputVisits = 1024

// needsWalk is what an Arg.Needs walk has left.
type needsWalk struct{ left, visits int }

// nonNullItems is Arg.NonNullItems of an input object: every list at
// any depth whose items may not be null, at most maxInputPaths paths.
func (g *generator) nonNullItems(def *ast.Definition) []string {
	return g.nonNullLists(def, "", map[string]bool{}, &needsWalk{maxInputPaths, maxInputVisits})
}

// nonNullLists walks def's fields under prefix for nonNullItems; seen stops
// a type that holds itself.
func (g *generator) nonNullLists(def *ast.Definition, prefix string, seen map[string]bool, w *needsWalk) []string {
	if seen[def.Name] || w.left <= 0 || w.visits <= 0 {
		return nil
	}
	w.visits--
	seen[def.Name] = true
	defer delete(seen, def.Name)
	var out []string
	for _, fl := range def.Fields {
		p := fl.Name
		if prefix != "" {
			p = prefix + "." + fl.Name
		}
		for t := fl.Type; t.Elem != nil && w.left > 0; t = t.Elem {
			p += "[]"
			if t.Elem.NonNull {
				out = append(out, p)
				w.left--
			}
		}
		if fd := g.schema.Types[fl.Type.Name()]; fd != nil && fd.Kind == ast.InputObject {
			out = append(out, g.nonNullLists(fd, p, seen, w)...)
		}
	}
	slices.Sort(out)
	return out
}

// needs is Arg.Needs of an input object, at most maxInputPaths paths.
func (g *generator) needs(def *ast.Definition, flagLevels int) []string {
	return g.neededFields(def, "", 1, flagLevels, false, map[string]bool{}, &needsWalk{maxInputPaths, maxInputVisits})
}
