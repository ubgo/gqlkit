package commandgen

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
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
	// ops is the operation of each generated command; shapes its answer's
	// shape, for Model.Page and Model.Select.
	ops     map[*commandspec.Command]*Operation
	shapes  map[*commandspec.Command]shape
	selects map[*commandspec.Command]string
	// columns are the default columns given to a command, so finish can
	// tell them from ones a hook set.
	columns map[*commandspec.Command][]commandspec.Column
	summary Summary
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
		schema: schema, cfg: cfg, opts: o, list: l,
		generated: map[*commandspec.Command]string{}, ops: map[*commandspec.Command]*Operation{},
		shapes: map[*commandspec.Command]shape{}, selects: map[*commandspec.Command]string{}, scalarsSeen: map[string]bool{},
		columns: map[*commandspec.Command][]commandspec.Column{},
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
	l.Commands = slices.DeleteFunc(l.Commands, func(c *commandspec.Command) bool { return c == nil })
	commandspec.FillList(l)
	for _, c := range l.Commands {
		if c.Name = strings.Join(strings.Fields(c.Name), " "); c.Name == "" {
			return fmt.Errorf("a command of %s has no name", describeCmd(c))
		}
		slices.Sort(c.Values)
		c.Values = slices.Compact(c.Values)
		for _, a := range c.Args {
			d, err := plainValue(a.Default)
			if err != nil {
				return fmt.Errorf("command %s: argument %s: Default: %w", c.Name, a.Name, err)
			}
			a.Default = d
		}
		g.limitColumns(c)
		g.pagedLimit(c)
		g.checkFlags(c)
	}
	g.resolveNames()
	g.flushPending()
	if err := g.checkNames(); err != nil {
		return err
	}
	if err := g.validateDocuments(); err != nil {
		return err
	}
	if err := commandspec.ValidateList(l); err != nil {
		return err
	}
	sort.SliceStable(l.Commands, func(i, j int) bool { return l.Commands[i].Name < l.Commands[j].Name })
	return nil
}

// limitColumns makes a command's default columns again when a hook changed
// Output.Table.MaxColumns: they were picked before the hooks ran. Columns a
// hook set stay as they are.
func (g *generator) limitColumns(c *commandspec.Command) {
	def := g.columns[c]
	if len(def) == 0 || c.Output == nil || g.list.Output.Table.MaxColumns == commandspec.DefaultMaxColumns {
		return
	}
	same := slices.EqualFunc(def, c.Output.Columns, func(a, b commandspec.Column) bool {
		return a.Title == b.Title && a.Path == b.Path && a.Width == b.Width && b.Func == nil
	})
	if same {
		c.Output.Columns = g.scalarColumns(g.shapes[c].itemType)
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
	var errs []string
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
			errs = append(errs, err.Error())
			continue
		}
		g.list.Commands = append(g.list.Commands, cmd)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

// operation describes a root field for filters, naming and hooks: its
// shape is read from the schema alone.
func (g *generator) operation(rf rootField) *Operation {
	op := &Operation{Name: rf.def.Name, Kind: rf.kind, Field: rf.def}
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
	cmd.Summary = firstSentence(cmd.Doc)
	if err := g.buildArgs(cmd, op); err != nil {
		return nil, err
	}
	sh := g.plainShape(f)
	cmd.List = sh.list
	cmd.Name, _ = g.commandName(op)
	g.generated[cmd] = cmd.Name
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

// plainShape is the shape of an unpaged answer: its item type and whether
// it is a list.
func (g *generator) plainShape(f *ast.FieldDefinition) shape {
	var sh shape
	if def := g.schema.Types[f.Type.Name()]; def != nil && isComposite(def) {
		sh.itemType = def
	}
	sh.list = f.Type.Elem != nil
	return sh
}

// applyShape sets a command's document, item selection, list flag, paging
// and default columns from a shape. sel is the item selection ("" for the
// generated default).
func (g *generator) applyShape(cmd *commandspec.Command, sh shape, sel string) {
	g.shapes[cmd] = sh
	itemSel := sel
	if itemSel == "" && sh.itemType != nil {
		itemSel = g.defaultSelection(sh.itemType, "").text
	}
	fullSel := itemSel
	if sh.wrap != nil {
		fullSel = sh.wrap(itemSel)
	}
	cmd.SelectPlaceholder = itemSel
	cmd.Document = g.document(cmd.Kind, g.ops[cmd], fullSel)
	cmd.List = sh.list
	cmd.Paging = sh.paging
	if sh.list && sh.itemType != nil && (cmd.Output == nil || (len(cmd.Output.Columns) == 0 && cmd.Output.From == "")) {
		if cmd.Output == nil {
			cmd.Output = &commandspec.CommandOutput{}
		}
		cmd.Output.Columns = g.scalarColumns(sh.itemType)
		if len(cmd.Output.Columns) == 0 {
			cmd.Output.Columns = nil
		}
		g.columns[cmd] = slices.Clone(cmd.Output.Columns)
	}
	if o := cmd.Output; o != nil && o.Columns == nil && o.Default == "" && o.FormatFlag == "" && o.Formats == nil && o.From == "" && o.Define == nil {
		cmd.Output = nil
	}
}

// document writes the operation: one variable per argument the command
// keeps (with the schema default, so an omitted non-null variable still
// validates), the root field call and the selection.
func (g *generator) document(kind string, op *Operation, sel string) string {
	f := op.Field
	var vars, call []string
	for _, a := range f.Arguments {
		if g.argDropped(op, a) {
			continue
		}
		v := "$" + a.Name + ": " + a.Type.String()
		if a.DefaultValue != nil {
			v += " = " + a.DefaultValue.String()
		}
		vars = append(vars, v)
		call = append(call, a.Name+": $"+a.Name)
	}
	var b strings.Builder
	b.WriteString(kind)
	if len(vars) > 0 {
		b.WriteString("(" + strings.Join(vars, ", ") + ")")
	}
	b.WriteString(" { " + f.Name)
	if len(call) > 0 {
		b.WriteString("(" + strings.Join(call, ", ") + ")")
	}
	if sel != "" {
		b.WriteString(" { " + sel + " }")
	}
	b.WriteString(" }")
	return b.String()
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

// describeCmd names a command by its operation, for errors.
func describeCmd(c *commandspec.Command) string {
	if c.Field != "" {
		return c.Kind + " " + c.Field
	}
	return "custom " + c.Name
}

// checkNames fails when two commands (or aliases, or a built-in) share a
// path, naming both.
func (g *generator) checkNames() error {
	owner := map[string]string{}
	if commandspec.IsTrue(g.list.Agents.Describe) {
		owner[commandspec.BuiltinDescribe] = "built-in describe"
	}
	if commandspec.IsTrue(g.list.Agents.RawAPI) {
		owner[commandspec.BuiltinAPI] = "built-in api"
	}
	var errs []string
	for _, c := range g.list.Commands {
		paths := []string{c.Name}
		group := ""
		if i := strings.LastIndex(c.Name, " "); i >= 0 {
			group = c.Name[:i]
		}
		for _, a := range c.Aliases {
			if group != "" && !strings.Contains(a, " ") {
				a = group + " " + a
			}
			paths = append(paths, a)
		}
		for _, p := range paths {
			if prev, ok := owner[p]; ok {
				errs = append(errs, fmt.Sprintf("command %q is given by both %s and %s; rename one in a hook", p, prev, describeCmd(c)))
				continue
			}
			owner[p] = describeCmd(c)
		}
	}
	// A leaf command cannot also be a group.
	for _, c := range g.list.Commands {
		for _, d := range g.list.Commands {
			if strings.HasPrefix(d.Name, c.Name+" ") {
				errs = append(errs, fmt.Sprintf("command %q (%s) is also the group of %q (%s)", c.Name, describeCmd(c), d.Name, describeCmd(d)))
			}
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)
		return fmt.Errorf("%s", strings.Join(slices.Compact(errs), "\n"))
	}
	return nil
}

// validateDocuments checks every command, resolver and fallback document
// against the schema, and computes secret paths from the real selection.
func (g *generator) validateDocuments() error {
	var errs []string
	check := func(where, doc string) *ast.QueryDocument {
		q, list := gqlparser.LoadQueryWithRules(g.schema, doc, nil)
		if len(list) > 0 {
			errs = append(errs, fmt.Sprintf("%s: invalid document: %v\n  %s", where, list, doc))
			return nil
		}
		return q
	}
	for _, c := range g.list.Commands {
		c.SecretPaths, c.SecretWhen = nil, nil
		if c.Document == "" {
			continue
		}
		q := check("command "+c.Name, c.Document)
		if q == nil || len(q.Operations) == 0 {
			continue
		}
		root, ok := q.Operations[0].SelectionSet[0].(*ast.Field)
		if !ok {
			continue
		}
		def := g.schema.Types[root.Definition.Type.Name()]
		if def == nil || len(root.SelectionSet) == 0 {
			continue
		}
		base := ""
		if root.Definition.Type.Elem != nil {
			base = "[]"
		}
		var paths []string
		when := map[string]string{}
		g.secretPathsOf(def, root.SelectionSet, base, &paths, when)
		for i, p := range paths {
			if strings.HasPrefix(p, "[]") {
				paths[i] = "." + p
				if w, ok := when[p]; ok {
					delete(when, p)
					when[paths[i]] = w
				}
			}
		}
		c.SecretPaths = paths
		if len(when) > 0 {
			c.SecretWhen = when
		}
	}
	for _, key := range slices.Sorted(maps.Keys(g.list.Arguments)) {
		if r := g.list.Arguments[key].Resolve; r != nil {
			check("resolver "+key, r.Query)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(g.list.Values)) {
		if fb := g.list.Values[name].Fallback; fb != nil {
			check("value "+name+" fallback", fb.Query)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

// plainValue turns a default into the plain JSON types (string, float64,
// bool, []any, map[string]any, nil) the runner reads and the generated
// code can spell.
func plainValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// scalarColumns are the default table columns of an item type: its
// selectable fields that are neither objects nor lists, up to
// output.table.maxColumns.
func (g *generator) scalarColumns(item *ast.Definition) []commandspec.Column {
	var cols []commandspec.Column
	for _, f := range g.selectable(item) {
		if d := g.schema.Types[f.Type.Name()]; d != nil && isComposite(d) {
			continue
		}
		if f.Type.Elem != nil {
			continue
		}
		cols = append(cols, commandspec.ColumnFromPath(f.Name))
		if len(cols) == g.list.Output.Table.MaxColumns {
			break
		}
	}
	return cols
}

// connectionItems finds the items of a connection-shaped object by the
// paging.relay.items paths ("nodes", "edges.node"): the jq path that lists
// them and their type; nil when def is not a connection.
func (g *generator) connectionItems(def *ast.Definition) (string, *ast.Definition) {
	if def.Kind != ast.Object {
		return "", nil
	}
	for _, it := range g.list.Paging.Relay.Items {
		parts := strings.Split(it, ".")
		lf := def.Fields.ForName(parts[0])
		if lf == nil || lf.Type.Elem == nil {
			continue
		}
		ld := g.schema.Types[lf.Type.Name()]
		if ld == nil {
			continue
		}
		switch len(parts) {
		case 1:
			if isComposite(ld) && ld.Kind == ast.Object {
				return "." + parts[0], ld
			}
		case 2:
			nf := ld.Fields.ForName(parts[1])
			if nf == nil || nf.Type.Elem != nil {
				continue
			}
			if nd := g.schema.Types[nf.Type.Name()]; nd != nil && isComposite(nd) {
				return "[." + parts[0] + "[]." + parts[1] + "]", nd
			}
		}
	}
	return "", nil
}

// isConnection reports whether def is a connection-shaped object.
func (g *generator) isConnection(def *ast.Definition) bool {
	if def == nil {
		return false
	}
	_, node := g.connectionItems(def)
	return node != nil
}

// fallbackSummary is a command's summary when the schema gives none: a sentence built from the operation's name and kind
// ("Create a todo", "List todos", "Get a user", "Run the ping query"), so
// no command is ever listed without one.
func (g *generator) fallbackSummary(f *ast.FieldDefinition, kind string, sh shape, listLike bool) string {
	words := fieldWords(f.Name)
	verbFirst := len(words) > 1 && (kind == commandspec.KindMutation || slices.Contains(commandspec.DefaultVerbs, words[0]))
	switch {
	case verbFirst:
		return sentence(append([]string{words[0]}, withArticle(words[1:])...))
	case kind == commandspec.KindQuery && listLike:
		noun := words
		if len(noun) > 1 && slices.Contains(trailingPageWords, noun[len(noun)-1]) {
			noun = noun[:len(noun)-1]
		}
		if !anyPlural(noun) {
			return sentence(append(append([]string{"list"}, noun...), "results"))
		}
		return sentence(append([]string{"list"}, noun...))
	case kind == commandspec.KindQuery && sh.itemType != nil && len(f.Arguments) == 0:
		// A query with no arguments reads one thing (me, viewer, settings).
		if len(words) == 1 && words[0] == "me" {
			return "Show me"
		}
		return sentence(append([]string{"show", "the"}, words...))
	case kind == commandspec.KindQuery && sh.itemType != nil:
		return sentence(append([]string{"get"}, withArticle(words)...))
	}
	return sentence(append(append([]string{"run", "the"}, words...), kind))
}

// withArticle puts "a" or "an" before a singular noun phrase; a plural one
// ("all todos", "users") is returned as it is.
func withArticle(noun []string) []string {
	last := noun[len(noun)-1]
	if depluralise(last) != last || slices.Contains([]string{"all", "every", "each", "many"}, noun[0]) {
		return noun
	}
	return append([]string{article(noun[0])}, noun...)
}

// article is "an" before a word that starts with a vowel sound, else "a":
// "an item", "an update", "a user", "a URL".
func article(w string) string {
	switch {
	case strings.ContainsRune("aeio", rune(w[0])):
		return "an"
	case w[0] == 'u':
		for _, p := range []string{"us", "uni", "uri", "url", "uu", "uti"} {
			if strings.HasPrefix(w, p) {
				return "a"
			}
		}
		return "an"
	}
	return "a"
}

// sentence joins words into a sentence with a capital first letter.
func sentence(words []string) string {
	s := strings.Join(words, " ")
	return strings.ToUpper(s[:1]) + s[1:]
}

// anyPlural reports whether a word of a noun phrase is plural ("widgets by
// offset" is; "search" is not).
func anyPlural(words []string) bool {
	for _, w := range words {
		if depluralise(w) != w {
			return true
		}
	}
	return false
}
