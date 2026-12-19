// Package commandgen turns a GraphQL schema and a commands config
// (commands.config.jsonc) into a command list (commands.gen.json) and an
// llms.txt page. The runner module gqlkit-commands turns the list into a
// command-line app; nothing here runs at the app's run time.
package commandgen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// Input is everything one generation needs.
type Input struct {
	Schema *ast.Schema
	// SchemaText is the SDL as read, for the schema hash.
	SchemaText []byte
	Config     *commandspec.Config
	// ConfigText is the config file as read, for the config hash.
	ConfigText []byte
	// Generator is the gqlkit version written into the list.
	Generator string
}

// Output is the generated files.
type Output struct {
	List *commandspec.List
	// Files maps file name to content: commands.gen.json and, unless turned
	// off, the llms.txt page.
	Files map[string][]byte
	// Notes are what the generator decided that the config author should
	// know, one line each, by command: a flattened field flag that kept its
	// argument's prefix because its short name clashes. generate-commands
	// prints them.
	Notes []string
}

type generator struct {
	schema *ast.Schema
	cfg    *commandspec.Config
	list   *commandspec.List
	// pending are notes of the command being built (named by its field
	// until its command name is known); notes are the finished ones.
	pending []pendingNote
	notes   []string
}

// pendingNote is a note about the command of a root field.
type pendingNote struct {
	field, text string
}

// Generate builds the command list. Every document it writes is validated
// against the schema; an unsplittable name, a name collision, an unknown
// config key or an invalid document fails with a message naming the cause.
func Generate(in Input) (*Output, error) {
	cfg := in.Config
	commandspec.Fill(cfg)
	if err := commandspec.Validate(cfg); err != nil {
		return nil, err
	}
	g := &generator{schema: in.Schema, cfg: cfg}
	g.list = &commandspec.List{
		Format:      commandspec.FormatVersion,
		Generator:   in.Generator,
		SchemaHash:  hash(in.SchemaText),
		ConfigHash:  hash(in.ConfigText),
		App:         cfg.App,
		Server:      cfg.Server,
		Auth:        cfg.Auth,
		Profiles:    cfg.Profiles,
		ProjectFile: cfg.ProjectFile,
		Values:      cfg.Values,
		Arguments:   map[string]*commandspec.ListBinding{},
		Flags:       cfg.Flags,
		Output:      cfg.Output,
		Secrets:     cfg.Secrets,
		Paging:      cfg.Paging,
		Errors:      cfg.Errors,
		Hooks:       cfg.Hooks,
		Agents:      cfg.Agents,
		Groups:      cfg.Commands.Groups,
		ListVerb:    listVerb(cfg.Naming.QueryList),
	}
	if g.list.Values == nil {
		g.list.Values = map[string]*commandspec.Value{}
	}
	if err := g.checkConfigFields(); err != nil {
		return nil, err
	}
	if err := g.buildCommands(); err != nil {
		return nil, err
	}
	if err := g.addCustom(); err != nil {
		return nil, err
	}
	if err := g.checkNames(); err != nil {
		return nil, err
	}
	if err := g.validateDocuments(); err != nil {
		return nil, err
	}
	if err := g.fillOpRefs(); err != nil {
		return nil, err
	}
	sort.Slice(g.list.Commands, func(i, j int) bool { return g.list.Commands[i].Name < g.list.Commands[j].Name })

	listJSON, err := g.list.Encode()
	if err != nil {
		return nil, err
	}
	slices.Sort(g.notes)
	out := &Output{List: g.list, Files: map[string][]byte{commandspec.ListFile: listJSON}, Notes: g.notes}
	if name := *cfg.Agents.LlmsTxt; name != "" {
		out.Files[name] = []byte(Llms(g.list))
	}
	return out, nil
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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

// included applies operations.include and operations.exclude.
func (g *generator) included(rf rootField) bool {
	match := func(globs []string) bool {
		for _, glob := range globs {
			for _, name := range []string{rf.def.Name, rf.typeName + "." + rf.def.Name} {
				if ok, _ := path.Match(glob, name); ok {
					return true
				}
			}
		}
		return false
	}
	return match(g.cfg.Operations.Include) && !match(g.cfg.Operations.Exclude)
}

// checkConfigFields fails on commands.<field> keys that name no root field.
func (g *generator) checkConfigFields() error {
	known := map[string]bool{}
	for _, rf := range g.rootFields() {
		known[rf.def.Name] = true
	}
	var unknown []string
	for name := range g.cfg.Commands.Fields {
		if !known[name] {
			unknown = append(unknown, name)
		}
	}
	slices.Sort(unknown)
	if len(unknown) > 0 {
		return fmt.Errorf("commands: %s is not a Query or Mutation field of the schema", strings.Join(unknown, ", "))
	}
	return nil
}

func (g *generator) buildCommands() error {
	var errs []string
	for _, rf := range g.rootFields() {
		if !g.included(rf) {
			continue
		}
		cmd, err := g.command(rf)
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

func (g *generator) command(rf rootField) (*commandspec.Command, error) {
	f := rf.def
	cc := g.cfg.Commands.Fields[f.Name]
	if cc == nil {
		cc = &commandspec.CommandConfig{}
	}
	cmd := &commandspec.Command{
		Kind:     rf.kind,
		Field:    f.Name,
		Aliases:  slices.Clone(cc.Aliases),
		Summary:  cc.Summary,
		Doc:      cc.Doc,
		Examples: cc.Examples,
		Hidden:   cc.Hidden,
		Returns:  f.Type.String(),
		Secrets:  cc.Secrets,
		Args:     []*commandspec.Arg{},
	}
	if cmd.Aliases == nil {
		cmd.Aliases = []string{}
	}
	if cmd.Doc == "" {
		cmd.Doc = strings.TrimSpace(f.Description)
	}
	if cmd.Summary == "" {
		cmd.Summary = firstSentence(cmd.Doc)
	}
	if cmd.Secrets == "" {
		cmd.Secrets = commandspec.SecretsMask
	}
	cmd.Sensitive = cc.Sensitive
	if err := g.buildArgs(cmd, f); err != nil {
		return nil, err
	}
	sh, err := g.detectShape(cmd, f)
	if err != nil {
		return nil, err
	}
	name, verb, err := g.commandName(f, rf.kind, sh.list || sh.paging != nil)
	if err != nil {
		return nil, err
	}
	cmd.Name = name
	cmd.Paging = sh.paging
	cmd.List = sh.list
	for _, n := range g.pending {
		g.notes = append(g.notes, "command "+name+": "+n.text)
	}
	g.pending = nil
	if cmd.Summary == "" {
		cmd.Summary = g.fallbackSummary(f, rf.kind, sh)
	}
	// A deprecated operation stays a command (scripts may use it) and
	// says so where people and agents read: its summary and help.
	if d := deprecation(f.Directives); d != nil && cc.Summary == "" {
		reason := deprecationReason(d)
		note := "Deprecated: " + reason
		cmd.Summary = strings.TrimSuffix(cmd.Summary, ".") + " (deprecated: " + strings.TrimSuffix(reason, ".") + ")"
		if cmd.Doc != "" {
			cmd.Doc += "\n\n" + note
		}
	}

	// Selection: the item selection is what --select replaces.
	itemSel := cc.Select
	if itemSel == "" && sh.itemType != nil {
		itemSel = g.defaultSelection(sh.itemType, "").text
	}
	fullSel := itemSel
	if sh.wrap != nil && cc.Select == "" {
		fullSel = sh.wrap(itemSel)
	} else if sh.wrap != nil {
		fullSel = sh.wrap(cc.Select)
	}
	cmd.SelectPlaceholder = itemSel
	cmd.Document = g.document(rf.kind, f, fullSel)

	// Confirmation: the config's, else {} for delete-like mutations.
	switch {
	case cc.Confirm != nil:
		cmd.Confirm = cc.Confirm
	case rf.kind == commandspec.KindMutation && slices.Contains(commandspec.DefaultConfirmVerbs, verb):
		cmd.Confirm = &commandspec.Confirm{}
	}

	cmd.Output = g.commandOutput(cc, sh)
	return cmd, nil
}

// document writes the operation: one variable per argument (with the
// schema default, so an omitted non-null variable still validates), the
// root field call and the selection.
func (g *generator) document(kind string, f *ast.FieldDefinition, sel string) string {
	var vars, call []string
	for _, a := range f.Arguments {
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

// commandOutput merges commands.<field>.output with generated columns.
func (g *generator) commandOutput(cc *commandspec.CommandConfig, sh shape) *commandspec.CommandOutput {
	out := &commandspec.CommandOutput{}
	if cc.Output != nil {
		*out = *cc.Output
	}
	if len(out.Columns) == 0 && sh.list && sh.itemType != nil && out.From == "" {
		out.Columns = g.scalarColumns(sh.itemType)
	}
	// A connection that is not paged (paging off, or arguments the paging
	// rules do not know) still tables its nodes, not the connection's own
	// scalars (totalCount alone).
	if len(out.Columns) == 0 && out.From == "" && !sh.list && sh.paging == nil && sh.itemType != nil {
		if from, node := g.connectionItems(sh.itemType); node != nil {
			out.From = from
			out.Columns = g.scalarColumns(node)
		}
	}
	if out.Columns == nil && out.Default == "" && out.FormatFlag == "" && out.Formats == nil && out.From == "" {
		return nil
	}
	return out
}

// addCustom puts the config's custom commands in the list.
func (g *generator) addCustom() error {
	names := slices.Sorted(maps.Keys(g.cfg.Custom))
	for _, name := range names {
		cu := g.cfg.Custom[name]
		spec := &commandspec.CustomSpec{Mode: cu.Mode, Replaces: cu.Replaces, Wraps: cu.Wraps, Passthrough: cu.Passthrough, Positional: cu.Args.Positional, Flags: cu.Args.Flags}
		switch cu.Mode {
		case commandspec.ModeAdd:
			g.list.Commands = append(g.list.Commands, &commandspec.Command{
				Name: strings.Join(strings.Fields(name), " "), Aliases: []string{}, Kind: commandspec.KindCustom, Custom: spec,
				Summary: cu.Summary, Doc: cu.Doc, Examples: cu.Examples, Hidden: cu.Hidden,
				Args: []*commandspec.Arg{}, Values: sortedUnique(cu.Uses), Secrets: commandspec.SecretsMask,
			})
		case commandspec.ModeReplace:
			i := slices.IndexFunc(g.list.Commands, func(c *commandspec.Command) bool { return c.Field == cu.Replaces })
			if i < 0 {
				return fmt.Errorf("custom.%s: replaces %q, which is not an included operation", name, cu.Replaces)
			}
			c := g.list.Commands[i]
			c.Name = strings.Join(strings.Fields(name), " ")
			c.Custom = spec
			if cu.Summary != "" {
				c.Summary = cu.Summary
			}
			if cu.Doc != "" {
				c.Doc = cu.Doc
			}
			if len(cu.Examples) > 0 {
				c.Examples = cu.Examples
			}
			c.Hidden = c.Hidden || cu.Hidden
			c.Values = sortedUnique(append(c.Values, cu.Uses...))
		case commandspec.ModeWrap:
			i := slices.IndexFunc(g.list.Commands, func(c *commandspec.Command) bool { return c.Name == cu.Wraps })
			if i < 0 {
				return fmt.Errorf("custom.%s: wraps %q, which is not a generated command", name, cu.Wraps)
			}
			c := g.list.Commands[i]
			if c.Custom != nil {
				return fmt.Errorf("custom.%s: %q is already custom (%s)", name, cu.Wraps, c.Custom.Mode)
			}
			c.Custom = spec
		}
	}
	return nil
}

func sortedUnique(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return slices.Compact(out)
}

// checkNames fails when two commands (or aliases, or a built-in) share a
// path, naming both.
func (g *generator) checkNames() error {
	owner := map[string]string{}
	for _, b := range g.cfg.App.Builtins {
		owner[b] = "built-in " + b
	}
	if commandspec.IsTrue(g.cfg.Agents.RawAPI) {
		owner[commandspec.BuiltinAPI] = "built-in api"
	}
	var errs []string
	describe := func(c *commandspec.Command) string {
		if c.Field != "" {
			return c.Kind + " " + c.Field
		}
		return "custom " + c.Name
	}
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
				errs = append(errs, fmt.Sprintf("command %q is given by both %s and %s; set commands.<field>.name on one", p, prev, describe(c)))
				continue
			}
			owner[p] = describe(c)
		}
	}
	// A leaf command cannot also be a group.
	for _, c := range g.list.Commands {
		for _, d := range g.list.Commands {
			if strings.HasPrefix(d.Name, c.Name+" ") {
				errs = append(errs, fmt.Sprintf("command %q (%s) is also the group of %q (%s)", c.Name, describe(c), d.Name, describe(d)))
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
		g.secretPathsOf(def, root.SelectionSet, base, &paths)
		for i, p := range paths {
			if strings.HasPrefix(p, "[]") {
				paths[i] = "." + p
			}
		}
		c.SecretPaths = paths
	}
	for _, key := range slices.Sorted(maps.Keys(g.list.Arguments)) {
		check("resolver "+key, g.list.Arguments[key].Resolve.Query)
	}
	for _, name := range slices.Sorted(maps.Keys(g.cfg.Values)) {
		if fb := g.cfg.Values[name].Fallback; fb != nil {
			check("values."+name+".fallback", fb.Query)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

// fillOpRefs writes the documents of auth.whoami, auth.login.verify and
// auth.logout.revoke: the operation's command document with the given
// selection.
func (g *generator) fillOpRefs() error {
	for _, ref := range []struct {
		key string
		op  *commandspec.OpRef
	}{{"auth.whoami", g.list.Auth.Whoami}, {"auth.login.verify", g.list.Auth.Login.Verify}, {"auth.logout.revoke", g.list.Auth.Logout.Revoke}} {
		if ref.op == nil {
			continue
		}
		var f *ast.FieldDefinition
		kind := ""
		for _, rf := range g.rootFields() {
			if rf.def.Name == ref.op.Operation {
				f, kind = rf.def, rf.kind
			}
		}
		if f == nil {
			return fmt.Errorf("%s.operation: %q is not a Query or Mutation field", ref.key, ref.op.Operation)
		}
		sel := ref.op.Select
		if sel == "" {
			if d := g.schema.Types[f.Type.Name()]; d != nil && isComposite(d) {
				sel = g.defaultSelection(d, "").text
			}
		}
		ref.op.Document = g.document(kind, f, sel)
		ref.op.Kind = kind
		if _, list := gqlparser.LoadQueryWithRules(g.schema, ref.op.Document, nil); len(list) > 0 {
			return fmt.Errorf("%s: invalid document: %v\n  %s", ref.key, list, ref.op.Document)
		}
	}
	return nil
}

// listVerb keeps naming.queryList in the list only when it differs from
// the default, so lists built with the default stay unchanged.
func listVerb(v string) string {
	if v == commandspec.DefaultQueryList {
		return ""
	}
	return v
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
		if len(cols) == g.cfg.Output.Table.MaxColumns {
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
	for _, it := range g.cfg.Paging.Relay.Items {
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

// fallbackSummary is a command's summary when neither the config nor the
// schema gives one: a sentence built from the operation's name and kind
// ("Create a todo", "List todos", "Get a user", "Run the ping query"), so
// no command is ever listed without one.
func (g *generator) fallbackSummary(f *ast.FieldDefinition, kind string, sh shape) string {
	words := commandspec.CamelWords(f.Name)
	verbFirst := len(words) > 1 && (kind == commandspec.KindMutation || slices.Contains(g.cfg.Naming.Verbs, words[0]))
	switch {
	case verbFirst:
		return sentence(append([]string{words[0]}, withArticle(words[1:])...))
	case kind == commandspec.KindQuery && (sh.list || sh.paging != nil || g.isConnection(sh.itemType)):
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
