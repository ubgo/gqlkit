package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

type generator struct {
	schema *ast.Schema
	cfg    Config
	opts   *options
	list   *commandspec.List
	// ops is the operation of each generated command, generated the name
	// Naming gave it, a string of its own (nameIsHooks), and selects the selection a hook gave.
	ops       map[*commandspec.Command]*Operation
	generated map[*commandspec.Command]string
	selects   map[*commandspec.Command]string
	// facts are what the generator wrote into the structs a hook gets, by the
	// struct, commandOf the command of each argument, and schemaText the schema:
	// a hook may only read them. refused are the errors of the model's methods.
	facts      map[any]facts
	commandOf  map[*commandspec.Arg]*commandspec.Command
	schemaText string
	refused    []error
	// flags is the flag name the generator gave each argument: any other is a
	// hook's. defaults are the schema's.
	flags    map[*commandspec.Arg]string
	defaults map[*commandspec.Arg]any
	// chosen are the arguments whose Default a hook set, fixed those whose Set
	// became one, since a person may give another; spread are secret by another
	// command, and there the fields of an object that every run sends.
	chosen, fixed, spread, there map[*commandspec.Arg]bool
	// choseFlag are the arguments whose flag's name is a hook's.
	choseFlag map[*commandspec.Arg]bool
	// sent are the values a hook's Default, or paging, makes the code send
	// where nobody gives one.
	sent map[*commandspec.Arg]any
	// pageStart are the values of a paged command's arguments that the schema
	// requires: a run without them asks for the first page.
	pageStart map[*commandspec.Arg]any
	// renamed are the runner flags a command has under another name, since
	// its own argument has theirs.
	renamed map[*commandspec.Command]map[string]string
	nouns   map[string]bool
	// documents are the app's own (Model.Document).
	documents []*document
	// secretTypes are the secret fields of input types, "Step.password", and
	// the secret arguments of root fields, "mutation login.pin".
	secretTypes map[string]bool
	// copied are the settings Model.Copy starts with, and names the
	// ones Model.Rename gave.
	copied map[any]settings
	names  map[*commandspec.Command]string
	// settled is the plan of the package, once everything is checked.
	settled *plan
	notes   []note
	// leftOut are the commands whose answer lacks a deprecated field, by the
	// field, "User.email".
	leftOut map[string][]string
	// shared are the commands of each line about a name that members of a union
	// give different types.
	shared map[string][]string
	// fillAll are the calls of Model.FillAll, for the copies made after them.
	fillAll []fillAll
}

// note is a line of the summary about a command, whose name may still change.
type note struct {
	c    *commandspec.Command
	text string
}

func newGenerator(schema *ast.Schema, cfg Config, o *options) *generator {
	return &generator{
		schema: schema, cfg: cfg, opts: o, list: &commandspec.List{}, nouns: schemaNouns(schema),
		ops: map[*commandspec.Command]*Operation{}, generated: map[*commandspec.Command]string{},
		selects: map[*commandspec.Command]string{}, facts: map[any]facts{}, commandOf: map[*commandspec.Arg]*commandspec.Command{}, schemaText: schemaText(schema),
		flags: map[*commandspec.Arg]string{}, defaults: map[*commandspec.Arg]any{}, chosen: map[*commandspec.Arg]bool{}, fixed: map[*commandspec.Arg]bool{}, spread: map[*commandspec.Arg]bool{}, there: map[*commandspec.Arg]bool{}, sent: map[*commandspec.Arg]any{},
		pageStart: map[*commandspec.Arg]any{}, copied: map[any]settings{}, names: map[*commandspec.Command]string{},
		leftOut: map[string][]string{}, shared: map[string][]string{}, choseFlag: map[*commandspec.Arg]bool{},
		renamed: map[*commandspec.Command]map[string]string{},
	}
}

func (g *generator) note(c *commandspec.Command, format string, args ...any) {
	g.notes = append(g.notes, note{c, fmt.Sprintf(format, args...)})
}

// build makes the commands, runs the hooks and checks the result.
func (g *generator) build(pkg string) (*Model, error) {
	if err := g.buildCommands(); err != nil {
		return nil, err
	}
	m := &Model{List: g.list, Package: pkg, Schema: g.schema, g: g}
	said := g.newAgreement(m)
	if err := g.checkFacts(m); err != nil {
		return nil, err
	}
	for i, h := range g.opts.hooks {
		err := callHook(h, m)
		if err := errors.Join(allRefused(err, g.refused), g.checkFacts(m)); err != nil {
			return nil, err
		}
		if err := said.after(m, i); err != nil {
			return nil, err
		}
	}
	if err := g.finish(); err != nil {
		return nil, err
	}
	p := g.plan(m)
	if err := p.planTypes(); err != nil {
		return nil, err
	}
	var err error
	if p.code, err = g.codeFields(p); err != nil {
		return nil, err
	}
	g.settled = p
	if g.opts.requireHelp {
		if missing := MissingHelp(g.list); len(missing) > 0 {
			return nil, fmt.Errorf("RequireHelp: %d without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):\n  %s", len(missing), strings.Join(missing, "\n  "))
		}
	}
	return m, nil
}

// finish checks what the hooks made, command by command, and settles what
// follows from it. Every fault is told, not only the first.
func (g *generator) finish() error {
	l := g.list
	ownCopies(l)
	if err := g.settleList(); err != nil {
		return err
	}
	if len(l.Secrets.When) > 0 { // the default selections were written before the hooks said so
		for _, c := range l.Commands {
			if g.ops[c] != nil {
				g.ask(c)
			}
		}
	}
	l.Commands = slices.DeleteFunc(l.Commands, func(c *commandspec.Command) bool { return c == nil })
	for _, c := range l.Commands {
		if name := strings.Join(strings.Fields(c.Name), " "); name != c.Name {
			c.Name = name
		}
		if c.Name == "" {
			return fmt.Errorf("a command of %s has no name", describeCmd(c))
		}
	}
	g.resolveNames()
	slices.SortStableFunc(l.Commands, func(a, b *commandspec.Command) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(g.documents, func(a, b *document) int { return strings.Compare(a.name, b.name) }) // a hook may range over a map
	if err := g.checkNames(); err != nil {
		return err
	}
	g.takeDefaults()
	g.spreadSecrets()
	var errs []error
	for _, c := range l.Commands {
		if err := g.settleCommand(c); err != nil {
			errs = append(errs, inCommand(c, err))
		}
	}
	return errors.Join(errs...)
}

// takeDefaults tells the defaults the hooks set from the schema's, which only
// now stand in the arguments: a hook may set the very value the schema has, so
// that it is sent.
func (g *generator) takeDefaults() {
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			switch {
			case a == nil:
			case a.Default != nil:
				g.chosen[a] = true
			default:
				a.Default = g.defaults[a]
			}
		}
	}
}

// inCommand puts a command's name before each of its faults.
func inCommand(c *commandspec.Command, err error) error {
	lines := strings.Split(err.Error(), "\n")
	for i, l := range lines {
		lines[i] = "command " + c.Name + ": " + l
	}
	return errors.New(strings.Join(lines, "\n"))
}

// settleCommand checks one command.
func (g *generator) settleCommand(c *commandspec.Command) error {
	c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a == nil })
	if err := g.checkKind(c); err != nil {
		return err
	}
	var errs []error
	if added(c) {
		errs = append(errs, checkAdded(c))
	} else {
		if c.Paging != nil {
			errs = append(errs, g.checkPaging(c))
		}
		argFaults := g.checkArgs(c)
		errs = append(errs, argFaults...)
		g.startPaging(c)
		errs = append(errs, g.checkPageNeeds(c))
		if len(argFaults) == 0 {
			errs = append(errs, g.checkSwitchedOn(c))
		}
		g.noteUnsent(c)
		g.noteDeprecated(c)
		g.noteMembers(c)
		for _, path := range g.unprinted(c) {
			g.note(c, "the paging reads %s, which FilterFields drops: it is asked for and not printed", path)
		}
	}
	errs = append(errs, g.nameFlags(c), g.checkConfirm(c), g.checkOutput(c))
	return errors.Join(errs...)
}

// checkKind checks what a command is: generated, wrapped (ModeWrap) or added
// (ModeAdd).
func (g *generator) checkKind(c *commandspec.Command) error {
	switch {
	case c.Custom == nil && g.ops[c] == nil:
		return errors.New("a hook added it without Custom; a new command is Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}, and m.Copy makes another command of an operation")
	case c.Custom == nil:
		return nil
	case !slices.Contains(commandspec.ModeValues, c.Custom.Mode):
		return fmt.Errorf("Custom.Mode %q is not one of %s", c.Custom.Mode, strings.Join(commandspec.ModeValues, ", "))
	}
	x := c.Custom
	if x.Mode == commandspec.ModeWrap {
		var with string
		switch {
		case g.ops[c] == nil:
			return errors.New("Custom.Mode wrap is for a generated command; a new one is ModeAdd")
		case c.Paging != nil:
			with = "paging"
		case len(x.Flags) > 0:
			with = "Custom.Flags"
		case len(x.Positional) > 0:
			with = "Custom.Positional"
		case x.Passthrough:
			with = "Custom.Passthrough"
		default:
			return nil
		}
		return fmt.Errorf("Custom.Mode wrap and %s do not go together; write a command of your own (ModeAdd)", with)
	}
	switch {
	case x.OwnRequest:
		return errors.New("Custom.OwnRequest is for a wrapper (ModeWrap); a command written in Go has only the flags it names")
	case c.Paging != nil:
		return errors.New("Custom.Mode add and paging do not go together; a command written in Go pages by itself")
	case len(c.Args) > 0:
		return errors.New("Custom.Mode add and Args do not go together; use Custom.Positional and Custom.Flags")
	case g.ops[c] != nil:
		return errors.New("Custom.Mode add is for a new command, and this one is generated; use ModeWrap, or m.Remove it and m.Add your own")
	}
	c.Kind = commandspec.KindCustom
	return nil
}

// added is whether a command is written in Go.
func added(c *commandspec.Command) bool {
	return c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd
}

func wrapped(c *commandspec.Command) bool {
	return c.Custom != nil && c.Custom.Mode == commandspec.ModeWrap
}

// ownRequest is whether a wrapper sends a request of its own, which the flags
// that change the generated one do not reach.
func ownRequest(c *commandspec.Command) bool { return wrapped(c) && c.Custom.OwnRequest }

func (g *generator) buildCommands() error {
	var errs []error
	for _, root := range []struct {
		def  *ast.Definition
		kind string
	}{{g.schema.Query, commandspec.KindQuery}, {g.schema.Mutation, commandspec.KindMutation}} {
		if root.def == nil {
			continue
		}
		for _, f := range root.def.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			op := &Operation{Name: f.Name, Kind: root.kind, Field: f, nouns: g.nouns, ListLike: g.listLike(f)}
			g.facts[op] = readFacts(op, operationFacts)
			if slices.ContainsFunc(g.opts.filters, func(keep func(*Operation) bool) bool { return !keep(op) }) {
				continue
			}
			for _, a := range f.Arguments {
				if g.argDropped(op, a) && a.Type.NonNull && a.DefaultValue == nil {
					errs = append(errs, fmt.Errorf("%s %s: FilterArgs drops %s, which is required and has no default", op.Kind, op.Name, a.Name))
				}
			}
			g.list.Commands = append(g.list.Commands, g.command(op))
		}
	}
	return errors.Join(errs...)
}

// command is the command of an operation before any hook.
func (g *generator) command(op *Operation) *commandspec.Command {
	f := op.Field
	c := &commandspec.Command{
		Name: strings.Clone(g.commandName(op)), Kind: op.Kind, Field: f.Name, Returns: f.Type.String(),
		Doc: strings.TrimSpace(f.Description), List: f.Type.Elem != nil, Secrets: commandspec.SecretsMask,
	}
	c.Summary = commandspec.FirstSentence(c.Doc)
	if c.Summary == "" {
		c.Summary = g.fallbackSummary(op)
	}
	if d := deprecation(f.Directives); d != nil {
		reason := deprecationReason(d)
		c.Summary = strings.TrimSuffix(c.Summary, ".") + " (deprecated: " + strings.TrimSuffix(reason, ".") + ")"
		if c.Doc != "" {
			c.Doc += "\n\nDeprecated: " + reason
		}
	}
	g.ops[c], g.generated[c] = op, c.Name
	g.buildArgs(c, op)
	g.ask(c)
	return c
}

// describeCmd names a command by its operation, for errors.
func describeCmd(c *commandspec.Command) string {
	if c.Field != "" {
		return c.Kind + " " + c.Field
	}
	return "custom " + c.Name
}

// settleList fills and checks the list-wide settings.
func (g *generator) settleList() error {
	l := g.list
	setDefault(&l.Flags.Lists.Comma, commandspec.CommaEnums)
	setDefault(&l.Output.Table.MaxColumns, commandspec.DefaultMaxColumns)
	setDefault(&l.Secrets.Mask, commandspec.DefaultMask)
	setDefault(&l.Paging.PageSize, commandspec.DefaultPageSize)
	setDefault(&l.Paging.MaxItems, commandspec.DefaultMaxItems)
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if l.ListVerb != "" && l.ListVerb != "-" && !slices.ContainsFunc(l.Commands, func(c *commandspec.Command) bool { return strings.HasSuffix(c.Name, " "+l.ListVerb) }) {
		bad("ListVerb is %q, and no command of a group has that name, so no bare group would run one", l.ListVerb)
	}
	setDefault(&l.ListVerb, commandspec.DefaultQueryList)
	if !slices.Contains(commandspec.CommaValues, l.Flags.Lists.Comma) {
		bad("Flags.Lists.Comma %q is not one of %s", l.Flags.Lists.Comma, strings.Join(commandspec.CommaValues, ", "))
	}
	if l.Paging.PageSize < 0 || l.Paging.MaxItems < 0 || l.Output.Table.MaxColumns < 0 {
		bad("Paging.PageSize, Paging.MaxItems and Output.Table.MaxColumns must be more than 0")
	}
	for _, f := range l.RootFlags {
		if !commandspec.FlagPattern.MatchString(f) {
			bad("RootFlags: %q is not a flag's name (without the dashes)", f)
		}
	}
	return errors.Join(append(errs, g.checkSecretFields(), g.checkErrors())...)
}

func setDefault[T comparable](to *T, v T) {
	var zero T
	if *to == zero {
		*to = v
	}
}
