package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

type generator struct {
	schema *ast.Schema
	cfg    Config
	opts   *options
	list   *commandspec.List
	// pending are notes of the command being built (named by its field
	// until its command name is known); notes are the finished ones.
	pending []pendingNote
	notes   []string
	// generated holds the name Naming gave each generated command; one
	// that still has it after the hooks may be renamed when it is taken.
	generated map[*commandspec.Command]string
	// verbless are the generated commands whose field has two or more
	// words and no verb of commandspec.DefaultVerbs, for the summary's
	// notes.
	verbless map[*commandspec.Command]bool
	// flags holds the flag name the generator gave each argument; one a
	// hook changed (or an argument a hook added) is never renamed.
	flags map[*commandspec.Arg]string
	// filled are the flags m.Fill took away: a secret gets its own back, for
	// --<flag>-stdin.
	filled map[*commandspec.Arg]string
	// yielded are the flags beside a word that gave way (yieldFlags).
	yielded map[*commandspec.Command][]commandspec.Yielded
	// ops is the operation of each generated command; shapes its answer's
	// shape, for Model.Page and Model.Select.
	ops     map[*commandspec.Command]*Operation
	shapes  map[*commandspec.Command]shape
	selects map[*commandspec.Command]string
	// nouns are the last words of the schema's names (schemaNouns).
	nouns map[string]bool
	// columns are the default columns given to a command, so finish can
	// tell them from ones a hook set.
	columns map[*commandspec.Command][]commandspec.Column
	summary Summary
	// docs are the documents checked against the schema (validateDocuments),
	// by text: the commands', the lookups' and the fallbacks'.
	docs map[string]*ast.QueryDocument
	// defaults are the schema's argument defaults, so finish can tell them
	// from ones a hook set.
	defaults map[*commandspec.Arg]any
	// scalarsSeen are the custom scalars that arguments use with no
	// Config.Scalars kind, for the hints.
	scalarsSeen map[string]bool
}

// pendingNote is a note about the command of a root field.
type pendingNote struct {
	field, text string
}

func newGenerator(schema *ast.Schema, cfg Config, o *options) *generator {
	l := &commandspec.List{}
	commandspec.FillList(l)
	return &generator{
		schema: schema, nouns: schemaNouns(schema), cfg: cfg, opts: o, list: l,
		generated: map[*commandspec.Command]string{}, ops: map[*commandspec.Command]*Operation{},
		shapes: map[*commandspec.Command]shape{}, selects: map[*commandspec.Command]string{}, scalarsSeen: map[string]bool{},
		columns:  map[*commandspec.Command][]commandspec.Column{},
		defaults: map[*commandspec.Arg]any{}, flags: map[*commandspec.Arg]string{}, filled: map[*commandspec.Arg]string{},
		verbless: map[*commandspec.Command]bool{}, yielded: map[*commandspec.Command][]commandspec.Yielded{}, docs: map[string]*ast.QueryDocument{},
	}
}

// build makes the commands, runs the hooks and checks the result: unique
// names and flags, valid documents, the list's closed sets. Every problem
// fails with a message naming the command.
func (g *generator) build(pkg string) (*Model, error) {
	if err := g.buildCommands(); err != nil {
		return nil, err
	}
	m := &Model{List: g.list, Package: pkg, Schema: g.schema, g: g}
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			g.flags[a] = a.Flag
		}
	}
	for _, h := range g.opts.hooks {
		if err := h(m); err != nil {
			return nil, fmt.Errorf("hook: %w", err)
		}
	}
	if err := g.finish(); err != nil {
		return nil, err
	}
	if err := g.checkHelp(); err != nil {
		return nil, err
	}
	g.noteSkipped()
	slices.Sort(g.notes)
	g.notes = slices.Compact(g.notes)
	g.finishSummary()
	return m, nil
}

// finish settles what the hooks may have changed: defaults, the paged
// --limit, unique flags and names, documents and secret paths, and sorts
// the commands by name.
func (g *generator) finish() error {
	l := g.list
	commandspec.FillList(l)
	l.AppFlags = flagSettings(g.cfg)
	for _, c := range l.Commands {
		if c.Name = strings.Join(strings.Fields(c.Name), " "); c.Name == "" {
			return fmt.Errorf("a command of %s has no name", describeCmd(c))
		}
		g.secretsByStdin(c)
		g.takeValues(c)
		slices.Sort(c.Values)
		c.Values = slices.Compact(c.Values)
		g.pagedArgs(c)
		lastListTakesTheRest(c)
		g.secretObjects(c)
		dropSentNeeds(c)
		wholeDocs(c)
		for _, a := range c.Args {
			flagFromMapping(a)
			if err := g.settleDefault(a); err != nil {
				return fmt.Errorf("command %s: argument %s: Default %w", c.Name, a.Name, err)
			}
		}
		g.limitColumns(c)
		if err := g.checkFlags(c); err != nil {
			return err
		}
	}
	g.resolveNames()
	g.noteVerbless()
	g.noteEmpty()
	g.flushPending()
	if err := g.checkNames(); err != nil {
		return err
	}
	if err := g.checkSecrets(); err != nil {
		return err
	}
	if err := g.validateDocuments(); err != nil {
		return err
	}
	for _, c := range l.Commands {
		g.yieldFlags(c)
		g.noteFlags(c)
	}
	g.fillInputs()
	if err := commandspec.ValidateList(l); err != nil {
		return err
	}
	if err := errors.Join(commandspec.CheckExpressions(l), commandspec.CheckGlobs(l)); err != nil {
		return err
	}
	if err := g.checkFits(); err != nil {
		return err
	}
	for _, c := range l.Commands {
		g.keepForPaging(c)
		g.noteDropped(c)
	}
	sort.SliceStable(l.Commands, func(i, j int) bool { return l.Commands[i].Name < l.Commands[j].Name })
	return nil
}

// secretsByStdin gives a secret argument that m.Fill filled its flag back:
// it is mounted as --<flag>-stdin alone, the one way a person has to give a
// secret the app answers. Here, since Secret may be set after Fill.
func (g *generator) secretsByStdin(c *commandspec.Command) {
	for _, a := range c.Args {
		if flag := g.filled[a]; a.Secret && a.Source != nil && a.Flag == "" {
			a.Flag = flag
		}
	}
}

// flagFromMapping makes the flag of an argument with an Invert or a Bool
// mapping the one the mapping names: m.Arg("done").Invert =
// &commandspec.Invert{Flag: "open"} gives the flag --open, which sends
// done: false. An argument with no flag of its own (filled) keeps none;
// ValidateList reports the mismatch.
func flagFromMapping(a *commandspec.Arg) {
	if a.Source != nil {
		return
	}
	switch {
	case a.Invert != nil && a.Invert.Flag != "":
		a.Flag = a.Invert.Flag
	case a.Bool != nil && a.Bool.Flag != "":
		a.Flag = a.Bool.Flag
	}
}

// limitColumns makes a command's default columns again when a hook changed
// Output.Table.MaxColumns: they were picked before the hooks ran. Columns a
// hook set stay as they are.
func (g *generator) limitColumns(c *commandspec.Command) {
	def := g.columns[c]
	if len(def) == 0 || c.Output == nil || g.list.Output.Table.MaxColumns == commandspec.DefaultMaxColumns {
		return
	}
	if sameColumns(def, c.Output.Columns) {
		c.Output.Columns = g.defaultColumns(g.shapes[c], g.selects[c])
	}
}

// flushPending turns the pending notes into notes, by the command of each
// field.
func (g *generator) flushPending() {
	for _, n := range g.pending {
		name := n.field
		for c, op := range g.ops {
			if op.Name == n.field {
				name = c.Name
			}
		}
		g.notes = append(g.notes, "command "+name+": "+n.text)
	}
	g.pending = nil
}

// rootFields is every Query and Mutation field, in schema order, with its kind.
func (g *generator) rootFields() []rootField {
	var out []rootField
	for _, p := range []struct {
		def  *ast.Definition
		kind string
	}{{g.schema.Query, commandspec.KindQuery}, {g.schema.Mutation, commandspec.KindMutation}} {
		if p.def == nil {
			continue
		}
		for _, f := range p.def.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			out = append(out, rootField{f, p.kind, p.def.Name})
		}
	}
	return out
}

type rootField struct {
	def      *ast.FieldDefinition
	kind     string
	typeName string
}

func (g *generator) buildCommands() error {
	var errs []error
	for _, rf := range g.rootFields() {
		op := g.operation(rf)
		keep := true
		for _, f := range g.opts.filters {
			keep = keep && f(op)
		}
		if !keep {
			continue
		}
		cmd, err := g.command(rf, op)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g.list.Commands = append(g.list.Commands, cmd)
	}
	return errors.Join(errs...)
}

// operation describes a root field for filters, naming and hooks: its
// shape is read from the schema alone.
func (g *generator) operation(rf rootField) *Operation {
	op := &Operation{Name: rf.def.Name, Kind: rf.kind, Field: rf.def, nouns: g.nouns}
	// The paging shape is matched on argument names, input fields
	// included ("pagination.limit"), as on the built command.
	probe := &commandspec.Command{Kind: rf.kind}
	for _, a := range rf.def.Arguments {
		probe.Args = append(probe.Args, &commandspec.Arg{Name: a.Name, Kind: commandspec.ArgString})
		if d := g.schema.Types[a.Type.Name()]; d != nil && d.Kind == ast.InputObject && a.Type.Elem == nil {
			for _, fl := range d.Fields {
				probe.Args = append(probe.Args, &commandspec.Arg{Name: a.Name + "." + fl.Name, Kind: commandspec.ArgString})
			}
		}
	}
	def := g.schema.Types[rf.def.Type.Name()]
	if rf.kind == commandspec.KindQuery && def != nil {
		for _, style := range commandspec.PagingValues {
			if g.shapeOf(style, probe, rf.def, def) != nil {
				op.Paging = style
				break
			}
		}
	}
	op.ListLike = rf.def.Type.Elem != nil || op.Paging != "" || (def != nil && isComposite(def) && g.isConnection(def))
	return op
}

func (g *generator) command(rf rootField, op *Operation) (*commandspec.Command, error) {
	f := rf.def
	cmd := &commandspec.Command{
		Kind:    rf.kind,
		Field:   f.Name,
		Aliases: []string{},
		Doc:     strings.TrimSpace(f.Description),
		Returns: f.Type.String(),
		Secrets: commandspec.SecretsMask,
		Args:    []*commandspec.Arg{},
	}
	cmd.Summary = commandspec.FirstSentence(cmd.Doc)
	if err := g.buildArgs(cmd, op); err != nil {
		return nil, err
	}
	sh := g.plainShape(f)
	cmd.List = sh.list
	var verb string
	cmd.Name, verb = g.commandName(op)
	g.generated[cmd] = cmd.Name
	g.verbless[cmd] = verb == "" && len(fieldWords(op.Name)) > 1
	g.ops[cmd] = op
	if cmd.Summary == "" {
		cmd.Summary = g.fallbackSummary(f, rf.kind, sh, op.ListLike)
	}
	// A deprecated operation stays a command (scripts may use it) and
	// says so where people and agents read: its summary and help.
	if d := deprecation(f.Directives); d != nil {
		reason := deprecationReason(d)
		note := "Deprecated: " + reason
		cmd.Summary = strings.TrimSuffix(cmd.Summary, ".") + " (deprecated: " + strings.TrimSuffix(reason, ".") + ")"
		if cmd.Doc != "" {
			cmd.Doc += "\n\n" + note
		}
	}
	g.applyShape(cmd, sh, "")
	return cmd, nil
}

// describeCmd names a command by its operation, for errors.
func describeCmd(c *commandspec.Command) string {
	if c.Field != "" {
		return c.Kind + " " + c.Field
	}
	return "custom " + c.Name
}
