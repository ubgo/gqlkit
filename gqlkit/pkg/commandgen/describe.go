package commandgen

import (
	"bytes"
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// runnerDocs is what each runner flag does.
var runnerDocs = map[string]string{
	commandspec.FlagOutput:      "output format",
	commandspec.FlagJQ:          "jq expression over the answer",
	commandspec.FlagSelect:      "GraphQL selection that replaces the default",
	commandspec.FlagAll:         "follow every page",
	commandspec.FlagLimit:       "the first N items, following the pages",
	commandspec.FlagYes:         "answer yes to confirmations",
	commandspec.FlagDryRun:      "print the request and send nothing",
	commandspec.FlagShowSecrets: "print secret fields unmasked",
	commandspec.FlagNoHeaders:   "tables without a header row",
}

func (p *plan) describe() *about {
	g, l := p.g, p.g.list
	d := &about{
		App: p.app, Summary: commandspec.LineText(l.App.Summary), Groups: []aboutGroup{}, Commands: []aboutCommand{},
		raw: commandspec.On(l.Agents.RawAPI), describes: commandspec.On(l.Agents.Describe), runner: map[string]aboutRunner{},
	}
	for _, key := range commandspec.GlobalFlagValues {
		name, short, on := commandspec.FlagFor(g.cfg.Flags, key)
		if !on || key == commandspec.FlagShowSecrets && len(l.Secrets.Fields) == 0 {
			continue
		}
		doc := runnerDocs[key]
		if key == commandspec.FlagJSON {
			doc = "compact JSON on one line"
			if out, letter, on := commandspec.FlagFor(g.cfg.Flags, commandspec.FlagOutput); on && letter != "" {
				doc = "compact JSON (-" + letter + " json on one line)"
			} else if on {
				doc = "compact JSON (--" + out + " json on one line)"
			}
		}
		if g.cfg.Flags[key].Everywhere {
			doc += " (every command takes it)"
		}
		d.Flags = append(d.Flags, aboutListed{commandspec.ShowFlag(name, short), doc})
		d.runner[key] = aboutRunner{key, name, short}
	}
	for _, path := range l.GroupPaths() {
		group := aboutGroup{Name: path, Aliases: l.Groups[path], Summary: l.GroupSummary(path)}
		if c := g.runs(path); c != nil {
			group.Runs = c.Name
		}
		d.Groups = append(d.Groups, group)
	}
	for _, c := range l.Commands {
		d.Commands = append(d.Commands, p.aboutCommand(c))
	}
	p.aboutTypes(d)
	exits := map[int]string{}
	for code, name := range commandspec.ExitNames {
		exits[code] = name
	}
	for code, name := range l.Errors.Exits {
		n, _ := strconv.Atoi(code)
		exits[n] = name
	}
	for code := range 256 {
		if name, has := exits[code]; has {
			d.ExitCodes.set(strconv.Itoa(code), name)
		}
		if codes := commandspec.ExitSubCodes[code]; codes != nil {
			d.SubCodes.set(strconv.Itoa(code), codes)
		}
	}
	return d
}

// aboutTypes adds the input types and enums the arguments of the visible
// commands use.
func (p *plan) aboutTypes(d *about) {
	g := p.g
	used := map[string]bool{}
	var inputs ordered[fields]
	var enums ordered[[]string]
	for _, in := range p.objects {
		var f fields
		for _, x := range in.Fields {
			text := x.Type.String() + g.scalarWords(x.Type.Name())
			if x.DefaultValue != nil {
				text += " = " + x.DefaultValue.String()
			}
			f.set(x.Name, text)
			used[x.Type.Name()] = true
		}
		inputs.set(in.Name, f)
	}
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			used[commandspec.NamedType(a.Type)] = true
		}
	}
	for _, name := range sortedKeys(used) {
		if g.kindOf(name) == commandspec.ArgEnum {
			enums.set(name, enumValues(g.schema.Types[name]))
		}
	}
	if inputs.keys != nil {
		d.Inputs = &inputs
	}
	if enums.keys != nil {
		d.Enums = &enums
	}
}

func (p *plan) aboutCommand(c *commandspec.Command) aboutCommand {
	g := p.g
	d := aboutCommand{
		Name: c.Name, Aliases: c.Aliases, Kind: c.Kind, Operation: c.Field, Hidden: c.Hidden, Summary: commandspec.LineText(c.Summary),
		Examples: c.Examples, Flags: []aboutFlag{}, RunnerFlags: []aboutRunner{}, Returns: c.Returns, usage: p.typed(c),
	}
	if doc := strings.TrimSpace(c.Doc); commandspec.LineText(doc) != d.Summary {
		d.Doc = doc
	}
	if x := c.Custom; x != nil {
		d.Custom = &aboutCustom{x.Mode, x.Passthrough}
	}
	for _, f := range g.runnerFlags(c) {
		d.RunnerFlags = append(d.RunnerFlags, aboutRunner{f.key, g.runnerName(c, f.key), f.short})
	}
	if q := c.Confirm; q != nil {
		d.Confirm = &aboutConfirm{q.Message, "always", q.If}
		if q.If != "" {
			d.Confirm.Asks = "sometimes"
		}
	}
	if added(c) {
		p.aboutAdded(c, &d)
	} else {
		p.aboutArgs(c, &d)
	}
	if !added(c) || c.Output != nil {
		p.aboutOutput(c, &d)
	}
	if x := c.Paging; x != nil {
		field := func(path string) string {
			if path == "" {
				return ""
			}
			return "." + path
		}
		d.Paging = &aboutPaging{
			Style: x.Style, Limit: x.Limit, Cursor: x.Cursor, Offset: x.Offset, Page: x.Page, Next: field(x.Next),
			HasNext: field(x.HasNext), Total: field(x.Total), TotalPages: field(x.TotalPages), Start: x.Start,
			Items: cmp.Or(g.itemsPath(c), "."), Max: x.Max, PageSize: g.pageSize(x), MaxItems: g.list.Paging.MaxItems,
		}
	}
	return d
}

// aboutArgs are the words and flags of a generated command.
func (p *plan) aboutArgs(c *commandspec.Command, d *aboutCommand) {
	for _, a := range c.PositionalArgs() {
		word := commandspec.EnvName(a.Name)
		d.Positional = append(d.Positional, a.Name)
		d.usage += " " + usageWord(word, a.Required, a.Variadic)
		if a.Flag == "" {
			d.words = append(d.words, aboutWord{word, p.g.flagDoc(c, a), a.Kind, a.Variadic})
		}
	}
	for _, a := range c.Args {
		if a.Fill != nil {
			d.Filled = append(d.Filled, a.Name)
		}
		if a.Flag != "" {
			d.Flags = append(d.Flags, p.aboutFlag(c, a))
		}
	}
}

// aboutOutput is how a command prints.
func (p *plan) aboutOutput(c *commandspec.Command, d *aboutCommand) {
	g, o := p.g, outputOf(c)
	d.Output = &aboutOutput{Formats: g.formatsOf(c), Default: o.Default, FormatFlag: o.FormatFlag, FormatShort: o.FormatShort}
	if g.hasTable(c) {
		if g.tableOnTerminal(c) {
			d.Output.Terminal = commandspec.FormatTable
		}
		for _, col := range g.columnsOf(c) {
			d.Output.Columns = append(d.Output.Columns, aboutColumn{col.Title, col.Path})
		}
	}
	if o.FormatFlag != "" {
		d.Flags = append(d.Flags, aboutFlag{
			Flag: o.FormatFlag, Short: o.FormatShort, Kind: commandspec.ArgString, Choices: d.Output.Formats, Doc: runnerDocs[commandspec.FlagOutput], runner: true,
		})
	}
	root := g.rootOf(c)
	if root == nil {
		return
	}
	for _, s := range g.secretPaths(root) {
		d.Output.SecretPaths = append(d.Output.SecretPaths, jqTo(root, s.path))
	}
	if d.Output.SecretPaths != nil {
		d.Output.Secrets = cmp.Or(c.Secrets, commandspec.SecretsMask)
	}
}

// jqTo is a path of the answer's fields as jq, which names the lists it goes
// through: ".rows[].value".
func jqTo(root *ast.Field, path string) string {
	list := func(t *ast.Type) string {
		if t.Elem != nil {
			return "[]"
		}
		return ""
	}
	out, set := list(root.Definition.Type), root.SelectionSet
	if path != "" {
		for _, name := range strings.Split(path, ".") {
			out += "." + name
			if f := fieldNamed(set, name); f != nil && f.Definition != nil {
				out, set = out+list(f.Definition.Type), f.SelectionSet
			}
		}
	}
	if !strings.HasPrefix(out, ".") {
		out = "." + out
	}
	return out
}

// usageWord is a word in a usage line: KEY, [KEY], KEY..., [KEY...].
func usageWord(word string, required, list bool) string {
	if list {
		word += "..."
	}
	if !required {
		word = "[" + word + "]"
	}
	return word
}

func (p *plan) aboutFlag(c *commandspec.Command, a *commandspec.Arg) aboutFlag {
	g := p.g
	must := a.Required && a.Kind != commandspec.ArgObject && g.givenBy(a) == "" && g.pageStart[a] == nil
	f := aboutFlag{
		Flag: typedFlag(a), Short: a.Short, Arg: a.Name, Type: strings.TrimSuffix(a.Type, "!"), Kind: a.Kind, List: a.List, Required: must,
		Choices: a.Choices, Items: g.itemsOf(c, a), File: a.File, Secret: a.Secret || len(g.secretsIn(c, a)) > 0, Doc: g.flagDoc(c, a), Positional: a.Positional,
		runner: g.isRunnerLimit(c, a),
	}
	if f.runner {
		f.Doc = runnerDocs[commandspec.FlagLimit]
	}
	if g.objectList(c, a) {
		f.Kind = commandspec.ArgObject
	}
	if a.List && (plain(a) || g.objectList(c, a)) {
		f.ListForm = listForm(g.splits(a))
	}
	if a.Positional > 0 {
		f.word = commandspec.EnvName(a.Name)
	}
	sends := func(on, off any) {
		f.Kind, f.List, f.Choices, f.Sends = commandspec.ArgBool, false, nil, &ordered[any]{}
		f.Sends.set("true", on)
		f.Sends.set("false", off)
	}
	switch {
	case a.Secret:
		f.Kind, f.ValueKind, f.Required, f.Asked = commandspec.ArgBool, a.Kind, false, must
	case a.Bool != nil:
		sends(a.Bool.True, a.Bool.False)
	case a.Invert != nil:
		sends(false, true)
	}
	if !a.Secret && !f.List && f.Kind == commandspec.ArgBool {
		f.FalseForm = "--" + f.Flag + "=false"
	}
	if v := switchDefault(a); v != nil {
		if b, err := plainJSON(v, ""); err == nil {
			raw := json.RawMessage(bytes.TrimSpace(b))
			f.Default = &raw
		}
	}
	if without, differs := g.twoDefaults(c, a); differs && a.Bool == nil && a.Invert == nil {
		f.DefaultWhen = []defaultWhen{{When: parentOf(a), Default: f.Default}}
		if f.Default = nil; without != nil {
			if b, err := plainJSON(without, ""); err == nil {
				raw := json.RawMessage(bytes.TrimSpace(b))
				f.Default = &raw
			}
		}
	}
	return f
}

// listForm says how a list is given.
func listForm(splits bool) string {
	if splits {
		return "repeat the flag, or separate with commas"
	}
	return "repeat the flag"
}

// switchDefault is an argument's default as its flag gives it: what a switch
// sends the opposite of is the opposite, and one of two words is on or off.
func switchDefault(a *commandspec.Arg) any {
	on, isBool := a.Default.(bool)
	switch {
	case a.Invert != nil && isBool:
		return !on
	case a.Bool != nil && a.Default == a.Bool.True:
		return true
	case a.Bool != nil && a.Default == a.Bool.False:
		return false
	case a.Bool != nil:
		return nil
	}
	return a.Default
}

func (p *plan) aboutAdded(c *commandspec.Command, d *aboutCommand) {
	x := c.Custom
	d.Positional = x.Positional
	words, _ := customWords(c) // the command's code told a fault
	for _, w := range words {
		d.words = append(d.words, aboutWord{word: w.name, list: w.list})
		d.usage += " " + usageWord(w.name, !w.optional, w.list)
	}
	if x.Passthrough {
		d.usage += " -- COMMAND..."
	}
	for _, name := range sortedKeys(x.Flags) {
		f := x.Flags[name]
		about := aboutFlag{Flag: name, Short: f.Short, Kind: f.Type, Doc: p.g.customDoc(f), Required: f.Required, Choices: f.Choices}
		if f.Type == commandspec.CustomFlagList {
			about.Kind, about.List, about.ListForm = commandspec.CustomFlagString, true, listForm(p.g.customSplits(f))
		}
		d.Flags = append(d.Flags, about)
	}
}

// scalarWords says what a scalar of the schema's own takes, whose name says
// nothing: " (time)". It is empty for any other type.
func (g *generator) scalarWords(name string) string {
	d := g.schema.Types[name]
	switch {
	case d == nil || d.Kind != ast.Scalar || d.BuiltIn:
		return ""
	case g.anyScalar(name), g.kindOf(name) == commandspec.ArgJSON:
		return " (any JSON)"
	}
	return " (" + g.kindOf(name) + ")"
}
