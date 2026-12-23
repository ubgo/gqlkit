package commands

import (
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// describeCommand is `describe [--json|--llms] [COMMAND]`.
func (inv *invocation) describeCommand() *cobra.Command {
	var asJSON, llms bool
	cmd := &cobra.Command{
		Use:   "describe [COMMAND]",
		Short: "Describe every command (or one) for people and AI agents",
		Long:  "Describe every command, or one: a command of the list, a group, describe, api graphql or one of the app's own: flags, the runner flags each command takes, values, output, paging, exit codes. It prints JSON by default, indented on a terminal; --json prints it on one line. --llms prints the whole llms.txt page instead.",
		Args:  cobra.ArbitraryArgs,
		// The shell completes COMMAND word by word.
		ValidArgsFunction: completeCommandPath,
		RunE: func(cc *cobra.Command, args []string) error {
			return inv.describe(strings.Join(args, " "), asJSON || inv.g.json, llms)
		},
	}
	cmd.Flags().BoolVar(&asJSON, commandspec.DescribeFlagJSON, false, "machine-readable JSON")
	cmd.Flags().BoolVar(&llms, commandspec.DescribeFlagLlms, false, "print the llms.txt page")
	return cmd
}

func (inv *invocation) describe(name string, asJSON, llms bool) error {
	l := inv.list
	if llms && asJSON {
		return usage("--json and --llms choose different pages; pass one of them")
	}
	if llms && name != "" {
		return usage("--llms prints the whole page; run `%s describe --json %s` to describe one command", specText(l.App.Name), describeName(name))
	}
	if llms {
		_, err := io.WriteString(inv.app.out, commandspec.LlmsWith(l, commandspec.LlmsOptions{Flags: inv.app.opts.Flags, ClashPrefix: inv.app.clashPrefix, Gaps: inv.flagGaps(), MaskAll: inv.forceMask()}))
		return err
	}
	if name != "" {
		// The path is looked up as cobra runs it, so a group alias, a
		// command alias or both reach the same command.
		var one *output.Object
		cc := inv.mountedCommand(name)
		if c := inv.specOf[cc]; c != nil {
			one = inv.describeOne(c)
		} else if cc != nil {
			one = inv.describeTree(cc)
		} else {
			return usage("no command%s; run `%s describe` for the list", describeWords(name), specText(l.App.Name))
		}
		out := newObject()
		out.Set("app", l.App.Name)
		out.Set("version", inv.app.opts.Version)
		out.Set("command", one)
		inv.setExitCodes(out)
		return inv.describeWrite(out, asJSON)
	}
	out := newObject()
	out.Set("app", l.App.Name)
	out.Set("version", inv.app.opts.Version)
	out.Set("summary", l.App.Summary)
	var globals []any
	gaps := inv.flagGaps()
	for _, f := range commandspec.ListTranslationFlags(l, inv.app.opts.Flags) {
		o := newObject()
		o.Set("flag", f.Flag)
		o.Set("doc", f.Doc)
		if g := gaps[f.Key]; len(g) > 0 {
			// The commands that take it otherwise: "flag" is how
			// ("--yes" without -y), absent where they do not take it.
			o.Set("except", g)
		}
		globals = append(globals, o)
	}
	out.Set("flags", globals)
	var values []any
	for _, n := range sortedKeys(l.Values) {
		values = append(values, inv.describeValue(n))
	}
	if values == nil {
		values = []any{}
	}
	out.Set("values", values)
	out.Set("groups", describeGroups(l))
	var cmds []any
	for _, c := range l.Commands {
		cmds = append(cmds, inv.describeOne(c))
	}
	out.Set("commands", cmds)
	inv.setExitCodes(out)
	return inv.describeWrite(out, asJSON)
}

// describeWrite prints JSON (--json or a pipe) or a short text listing.
func (inv *invocation) describeWrite(out *output.Object, asJSON bool) error {
	if asJSON || !inv.app.tty(stdout) {
		if asJSON || !inv.pretty() {
			return output.WriteJSONLine(inv.app.out, out)
		}
	}
	return output.Write(inv.app.out, out, output.Options{Pretty: true})
}

// describeWords is a command path describe was given, quoted with a leading
// space for a message when every word has a command name's shape, else "":
// a value that slipped in is never repeated.
func describeWords(name string) typedPath {
	return typedPath{words: strings.Fields(name), quoted: true}
}

// describeName is the path to put in a suggested command line: as given
// when describeWords names it, else COMMAND.
func describeName(name string) typedPath {
	return typedPath{words: strings.Fields(name), otherwise: "COMMAND"}
}

// newObject is an empty object that prints its keys in the order set.
func newObject() *output.Object { return &output.Object{Values: map[string]any{}} }

func (inv *invocation) describeValue(n string) *output.Object {
	v := inv.list.Values[n]
	o := newObject()
	o.Set("name", n)
	if f := commandspec.OrDefault(v.Flag, ""); f != "" {
		o.Set("flag", f)
	}
	if v.Short != "" {
		o.Set("short", v.Short)
	}
	if inv.app.opts.Value != nil {
		o.Set("app", true)
	}
	if v.Default != nil {
		o.Set("default", *v.Default)
	}
	if v.Fallback != nil {
		o.Set("fallback", true)
	}
	if v.Doc != "" {
		o.Set("doc", v.Doc)
	}
	return o
}

// describeOne is one command's description.
func (inv *invocation) describeOne(c *commandspec.Command) *output.Object {
	o := newObject()
	o.Set("name", c.Name)
	if len(c.Aliases) > 0 {
		o.Set("aliases", c.Aliases)
	}
	o.Set("kind", c.Kind)
	if c.Kind == commandspec.KindCustom || c.Custom != nil {
		o.Set("custom", c.Custom)
	}
	if c.Field != "" {
		o.Set("operation", c.Field)
	}
	if c.Hidden {
		o.Set("hidden", true)
	}
	o.Set("summary", c.Summary)
	if c.Doc != "" {
		o.Set("doc", c.Doc)
	}
	if len(c.Examples) > 0 {
		o.Set("examples", c.Examples)
	}
	positional, flags := inv.describeInput(c, inv.mountedCommand(c.Name))
	if positional != nil {
		o.Set("positional", positional)
	}
	o.Set("flags", flags)
	o.Set("runnerFlags", inv.runnerFlags(inv.mountedCommand(c.Name)))
	var values []any
	for _, v := range c.Values {
		if inv.list.Values[v] != nil {
			values = append(values, inv.describeValue(v))
		}
	}
	if values != nil {
		o.Set("values", values)
	}
	if c.Confirm != nil {
		o.Set("confirm", c.Confirm)
	} else {
		o.Set("confirm", nil)
	}
	o.Set("output", inv.describeOutput(c))
	if c.Paging != nil {
		o.Set("paging", c.Paging)
	}
	if c.Returns != "" {
		o.Set("returns", c.Returns)
	}
	return o
}

// describeInput is a command's positional arguments (nil when it has none)
// and its flags, as mounted on cc: the command, or a bare group that runs
// it (which takes its flags but no words). One builder for both, so a
// group describes its flags with the same objects as the command.
func (inv *invocation) describeInput(c *commandspec.Command, cc *cobra.Command) (positional, flags []any) {
	flags = []any{}
	words := !inv.ours[cc]
	if words {
		for _, a := range positionals(c) {
			positional = append(positional, a.Name)
		}
	}
	for _, a := range c.Args {
		if f := inv.describeArg(a, inv.flagMounts[cc]); f != nil {
			if a.Positional > 0 && words {
				// The flag is the second way in: the word at that position.
				f.Set("positional", a.Positional)
			}
			flags = append(flags, f)
		}
	}
	if ff, ok := commandspec.CommandFormatFlag(inv.list, c); ok {
		f := newObject()
		f.Set("flag", ff.Name)
		if ff.Short != "" {
			f.Set("short", ff.Short)
		}
		f.Set("kind", commandspec.ArgString)
		f.Set("choices", ff.Formats)
		f.Set("doc", ff.Doc())
		flags = append(flags, f)
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			positional = append(positional, p)
		}
		if c.Custom.MoreArgs && words {
			positional = append(positional, "...")
		}
		for _, n := range sortedKeys(c.Custom.Flags) {
			d := c.Custom.Flags[n]
			f := newObject()
			f.Set("flag", n)
			if d.Short != "" {
				f.Set("short", d.Short)
			}
			f.Set("kind", d.Type)
			if d.Required {
				f.Set("required", true)
			}
			if len(d.Choices) > 0 {
				f.Set("choices", d.Choices)
			}
			if d.Doc != "" {
				f.Set("doc", d.Doc)
			}
			flags = append(flags, f)
		}
	}
	return positional, append(flags, inv.clashFlags(cc)...)
}

// describeArg is the flag of an argument; nil when no flag gives it. m is
// the translation flags of the command it is mounted on.
func (inv *invocation) describeArg(a *commandspec.Arg, m commandspec.FlagMount) *output.Object {
	if a.Flag == "" && a.Global == "" {
		return nil
	}
	f := newObject()
	switch {
	case a.Global != "":
		// The runner's flag fills it (the page size of a paged command),
		// under the name it has on the command.
		g, on := m.Get(a.Global)
		if !on {
			return nil
		}
		f.Set("flag", g.Name)
	case a.Secret:
		f.Set("flag", a.Flag+"-stdin")
	default:
		f.Set("flag", a.Flag)
	}
	if a.Short != "" {
		f.Set("short", a.Short)
	}
	f.Set("arg", a.Name)
	f.Set("type", strings.TrimSuffix(a.Type, "!"))
	describeKind(f, a)
	if len(a.Needs) > 0 {
		// Required fields only this flag's JSON gives.
		f.Set("needs", a.Needs)
	}
	if len(a.Choices) > 0 {
		f.Set("choices", a.Choices)
	}
	if a.Default != nil {
		f.Set("default", a.Default)
	}
	if a.Secret {
		f.Set("secret", true)
	}
	if a.File {
		f.Set("file", true)
	}
	if a.Kind == commandspec.ArgTime || a.Kind == commandspec.ArgDate {
		f.Set("forms", commandspec.TimeForms(inv.list, a.Kind))
	}
	if a.HiddenFlag {
		f.Set("hidden", true)
	}
	if a.Source != nil {
		f.Set("source", a.Source)
	}
	switch {
	case a.Global == commandspec.FlagLimit:
		// The runner's --limit fills the page size: one flag, the page
		// size and the stop, with the API argument's own text.
		f.Set("doc", commandspec.PageSizeHelp(a))
	case a.Doc != "":
		f.Set("doc", a.Doc)
	}
	return f
}

// describeKind sets a flag's kind and whether it is required. A secret's
// --<flag>-stdin is a switch: the value (valueKind) comes on stdin, and a
// terminal asks for it when the switch is left out.
func describeKind(f *output.Object, a *commandspec.Arg) {
	if a.Secret {
		f.Set("kind", commandspec.ArgBool)
		f.Set("valueKind", a.Kind)
		if a.Needed() {
			f.Set("requiredWithoutTerminal", true)
		}
		return
	}
	f.Set("kind", a.Kind)
	if a.List {
		f.Set("list", true)
	}
	if a.Needed() {
		f.Set("required", true)
	}
}

// describeOutput is how a command prints: its formats, columns and secret
// fields.
func (inv *invocation) describeOutput(c *commandspec.Command) *output.Object {
	o := newObject()
	o.Set("formats", commandspec.FormatNames(inv.list, c))
	if c.Output != nil && len(c.Output.Columns) > 0 {
		o.Set("columns", c.Output.Columns)
	}
	if f, ok := commandspec.CommandFormatFlag(inv.list, c); ok {
		o.Set("formatFlag", f.Name)
		if f.Short != "" {
			o.Set("formatShort", f.Short)
		}
	}
	if len(c.SecretPaths) > 0 {
		o.Set("secretPaths", c.SecretPaths)
		o.Set("secrets", c.Secrets)
	}
	return o
}

// exitCodes is the base and app exit codes by number.
func (inv *invocation) exitCodes() *output.Object {
	o := newObject()
	for _, e := range commandspec.ExitCodes(inv.list) {
		o.Set(e[0], e[1])
	}
	return o
}

// setExitCodes sets describe's exitCodes and subCodes.
func (inv *invocation) setExitCodes(out *output.Object) {
	out.Set("exitCodes", inv.exitCodes())
	out.Set("subCodes", exitSubCodes())
}

// exitSubCodes are the runner's codes that end with a base exit code
// beside its name, by exit code (commandspec.ExitSubCodes).
func exitSubCodes() *output.Object {
	o := newObject()
	for _, n := range slices.Sorted(maps.Keys(commandspec.ExitSubCodes)) {
		o.Set(strconv.Itoa(n), commandspec.ExitSubCodes[n])
	}
	return o
}

// mountedCommand is the command at a path under the root ("api graphql",
// "order list", an alias path); nil when there is none, or the path names
// the root.
func (inv *invocation) mountedCommand(name string) *cobra.Command {
	root := inv.app.root
	cc, rest, err := root.Find(strings.Fields(name))
	if err != nil || cc == nil || len(rest) > 0 || cc == root {
		return nil
	}
	return cc
}

// runnerFlags are the translation flags cc takes, as they are mounted
// there: the key (the flag's default name, as Options.Flags has it), the
// name and the short form. They are what the mount recorded, which is
// commandspec.MountFlags, so a script sees that a command has no --select
// before it passes one.
func (inv *invocation) runnerFlags(cc *cobra.Command) []any {
	out := []any{}
	for _, f := range inv.flagMounts[cc].Mounted() {
		o := newObject()
		o.Set("key", f.Key)
		o.Set("flag", f.Name)
		if f.Short != "" {
			o.Set("short", f.Short)
		}
		out = append(out, o)
	}
	return out
}

// describeTree describes a mounted command the list does not have: a
// group, describe, api and api graphql, or one of the app's own. It is
// read from the cobra tree: name, summary, its own flags with their help
// (the runner's under runnerFlags), the runner flags and the commands
// under it.
func (inv *invocation) describeTree(cc *cobra.Command) *output.Object {
	o := newObject()
	o.Set("name", strings.TrimPrefix(cc.CommandPath(), inv.app.root.Name()+" "))
	if len(cc.Aliases) > 0 {
		o.Set("aliases", cc.Aliases)
	}
	o.Set("kind", inv.treeKind(cc))
	if cc.Hidden {
		o.Set("hidden", true)
	}
	o.Set("summary", cc.Short)
	if cc.Long != "" && cc.Long != cc.Short {
		o.Set("doc", cc.Long)
	}
	if cc.Example != "" {
		o.Set("example", cc.Example)
	}
	if subs := visibleSubs(cc); subs != nil {
		o.Set("commands", subs)
	}
	if inv.ours[cc] {
		// A bare group runs its list command.
		for _, sub := range cc.Commands() {
			if sub.Name() == inv.listVerb() && inv.generated[sub] {
				o.Set("runs", strings.TrimPrefix(sub.CommandPath(), inv.app.root.Name()+" "))
			}
		}
	}
	o.Set("flags", inv.treeFlags(cc))
	o.Set("runnerFlags", inv.runnerFlags(cc))
	return o
}

// treeFlags are the flags describeTree lists: a bare group's are the
// flag objects of the list command it runs; any other command's are read
// from its cobra flags (the runner's are under runnerFlags).
func (inv *invocation) treeFlags(cc *cobra.Command) []any {
	if c := inv.groupList[cc]; c != nil {
		_, flags := inv.describeInput(c, cc)
		return flags
	}
	runner := map[string]bool{}
	for _, n := range inv.mounted[cc] {
		runner[n] = true
	}
	flags := []any{}
	cc.NonInheritedFlags().VisitAll(func(pf *pflag.Flag) {
		if runner[pf.Name] || pf.Name == commandspec.FlagHelp {
			return
		}
		f := newObject()
		f.Set("flag", pf.Name)
		if pf.Shorthand != "" {
			f.Set("short", pf.Shorthand)
		}
		f.Set("type", pf.Value.Type())
		if pf.DefValue != "" && pf.DefValue != "false" && pf.DefValue != "[]" {
			f.Set("default", pf.DefValue)
		}
		if pf.Hidden {
			f.Set("hidden", true)
		}
		if pf.Usage != "" {
			f.Set("doc", pf.Usage)
		}
		flags = append(flags, f)
	})
	return flags
}

// treeKind is the kind describe gives a command the list does not have.
func (inv *invocation) treeKind(cc *cobra.Command) string {
	if inv.ours[cc] {
		return describeKindGroup
	}
	for c := cc; c != nil; c = c.Parent() {
		if inv.builtinCmds[c] {
			return describeKindBuiltin
		}
	}
	return describeKindApp
}

// clashFlags are the translation flags cc (a command, or the bare group
// that runs it) takes under the clash name (--cli-output where an API
// argument owns --output), as the mount recorded them: each with the
// runner flag it stands for, and its help as cobra has it.
func (inv *invocation) clashFlags(cc *cobra.Command) []any {
	var out []any
	for _, m := range inv.flagMounts[cc].Mounted() {
		if !m.OwnName {
			continue
		}
		f := newObject()
		f.Set("flag", m.Name)
		if m.Short != "" {
			f.Set("short", m.Short)
		}
		f.Set("runner", m.AppName)
		if pf := cc.Flags().Lookup(m.Name); pf != nil {
			f.Set("doc", pf.Usage)
		}
		out = append(out, f)
	}
	return out
}

// Kinds describe gives a command that is not in the list: a group of the
// list's commands, the runner's describe and api, and the app's own (cobra's
// help and completion too).
const (
	describeKindGroup   = "group"
	describeKindBuiltin = "builtin"
	describeKindApp     = "app"
)

// describeGroups describes the list's visible groups: name, other names
// and summary.
func describeGroups(l *commandspec.List) []any {
	groups := []any{}
	for _, g := range l.GroupPaths() {
		o := newObject()
		o.Set("name", g)
		if a := l.Groups[g]; len(a) > 0 {
			o.Set("aliases", a)
		}
		o.Set("summary", l.GroupSummary(g))
		groups = append(groups, o)
	}
	return groups
}

// visibleSubs names the commands under cc that help shows.
func visibleSubs(cc *cobra.Command) []string {
	var subs []string
	for _, sub := range cc.Commands() {
		if !sub.Hidden {
			subs = append(subs, sub.Name())
		}
	}
	return subs
}
