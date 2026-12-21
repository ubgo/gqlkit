package commands

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// globals holds the parsed translation flags.
type globals struct {
	output      string
	json        bool
	jq          string
	selectSet   string
	all         bool
	limit       int
	yes         bool
	dryRun      bool
	showSecrets bool
	noHeaders   bool
}

// invocation is the state of one run: parsed flags and per-run caches.
type invocation struct {
	app  *App
	ctx  context.Context
	list *commandspec.List
	g    globals
	// cmd is the running cobra command, handed to Send and Value.
	cmd        *cobra.Command
	stdinTaken string // the flag that read stdin, so a second reader is refused

	flags flagSource // the running command's flags, for value flags

	values   map[string]resolvedValue
	resolved map[string]any
	lookups  []map[string]any // dry-run: requests a real run would make first
	// answers caches lookup answers by document and variables, so values
	// whose fallbacks share one query send it once per run.
	answers map[string]any
	// ours are the group commands the runner made (an app's own command
	// of the same name is a clash).
	ours map[*cobra.Command]bool
}

func newInvocation(a *App, ctx context.Context) *invocation {
	return &invocation{app: a, ctx: ctx, list: a.list, values: map[string]resolvedValue{}, resolved: map[string]any{}, answers: map[string]any{}, ours: map[*cobra.Command]bool{}}
}

// pflagSource reads value flags from a cobra flag set.
type pflagSource struct{ fs *pflag.FlagSet }

func (p pflagSource) valueFlag(name string) (string, bool) {
	f := p.fs.Lookup(name)
	if f == nil || !f.Changed {
		return "", false
	}
	return f.Value.String(), true
}

// flag is a translation flag's name and short form; on is false when the
// app turned it off.
func (inv *invocation) flag(name string) (string, string, bool) {
	return commandgen.FlagFor(inv.app.opts.Flags, name)
}

// mount adds the list's commands, their groups and the built-ins under the
// app's root, and checks that nothing clashes with the app's own commands
// and flags.
func (inv *invocation) mount(root *cobra.Command) error {
	l := inv.list
	var errs []string
	specOf := map[*cobra.Command]*commandspec.Command{}
	for _, c := range l.Commands {
		parent, err := inv.ensureGroups(root, c.Name)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		leaf := c.Name[strings.LastIndex(c.Name, " ")+1:]
		if clash := childNamed(parent, leaf); clash != nil {
			errs = append(errs, fmt.Sprintf("command %q of the list clashes with the app's own command %q; rename it in a generator hook (m.Field(\"<field>\").Name = ...)", c.Name, clash.CommandPath()))
			continue
		}
		cc := inv.commandFor(c, leaf)
		if err := inv.translationFlags(root, cc, c); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		parent.AddCommand(cc)
		specOf[cc] = c
	}
	// A bare group runs its list command, so it takes that command's
	// translation flags too (`order -o json`).
	for group := range inv.ours {
		for _, sub := range group.Commands() {
			if c := specOf[sub]; c != nil && sub.Name() == inv.listVerb() {
				if err := inv.translationFlags(root, group, c); err != nil {
					errs = append(errs, err.Error())
				}
			}
		}
	}
	for _, b := range inv.builtins() {
		if clash := childNamed(root, b.Name()); clash != nil {
			errs = append(errs, fmt.Sprintf("built-in %q clashes with the app's own command; turn it off with List.Agents in a generator hook", b.Name()))
			continue
		}
		root.AddCommand(b)
	}
	groupsRefuseArgs(root)
	if len(errs) > 0 {
		return fmt.Errorf("gqlkit-commands: %s", strings.Join(errs, "; "))
	}
	return nil
}

// childNamed is parent's subcommand called name (or with it as an alias).
func childNamed(parent *cobra.Command, name string) *cobra.Command {
	for _, c := range parent.Commands() {
		if c.Name() == name || slices.Contains(c.Aliases, name) {
			return c
		}
	}
	return nil
}

// translationFlags adds the translation flags a command needs, under the
// names the app chose. Each is added only where it fits: --all and --limit
// on paged commands, --yes on commands that confirm, --show-secrets where
// the answer has secret fields, --no-headers where a table is possible
// (custom commands get every one, as their code decides). The API's own
// arguments always keep their flag names: a translation flag whose name a
// command's argument already takes is added as --cli-<name> (no short
// form) on that command. --select is added only where the answer has a
// selection. A flag in the command's NoFlags is never added. A clash with
// the app's persistent flags fails.
func (inv *invocation) translationFlags(root, cc *cobra.Command, c *commandspec.Command) error {
	g := &inv.g
	fs := cc.Flags()
	inApp := func(name, short string) string {
		if root.PersistentFlags().Lookup(name) != nil {
			return "--" + name
		}
		if short != "" && root.PersistentFlags().ShorthandLookup(short) != nil {
			return "-" + short
		}
		return ""
	}
	custom := c.Kind == commandspec.KindCustom
	var errs []string
	add := func(flag string, define func(name, short string)) {
		name, short, on := inv.flag(flag)
		if !on || slices.Contains(c.NoFlags, flag) {
			return
		}
		if t := inApp(name, short); t != "" {
			errs = append(errs, fmt.Sprintf("%s: translation flag %s clashes with a flag of the app; rename or turn it off with Options.Flags[%q]", c.Name, t, flag))
			return
		}
		if fs.Lookup(name) != nil {
			// The command's own (API) argument keeps the name.
			name, short = inv.app.clashPrefix+name, ""
			if fs.Lookup(name) != nil || inApp(name, "") != "" {
				errs = append(errs, fmt.Sprintf("%s: translation flag --%s and its clash name --%s are both taken; rename it with Options.Flags[%q]", c.Name, strings.TrimPrefix(name, inv.app.clashPrefix), name, flag))
				return
			}
		}
		if short != "" && fs.ShorthandLookup(short) != nil {
			short = ""
		}
		define(name, short)
	}
	add(commandspec.FlagOutput, func(n, s string) {
		fs.StringVarP(&g.output, n, s, "", "output format: "+strings.Join(inv.formatNames(c), ", "))
	})
	add(commandspec.FlagJSON, func(n, s string) { fs.BoolVarP(&g.json, n, s, false, "compact JSON (same as -o json)") })
	add(commandspec.FlagJQ, func(n, s string) { fs.StringVarP(&g.jq, n, s, "", "jq expression over the answer") })
	// Where each fitting flag goes is commandgen.RunnerAdds (llms.txt
	// says the same); --no-headers also needs a table format.
	fits := func(flag string) bool { return commandgen.RunnerAdds(c, flag) }
	if fits(commandspec.FlagSelect) {
		add(commandspec.FlagSelect, func(n, s string) {
			fs.StringVarP(&g.selectSet, n, s, "", "GraphQL selection that replaces the default")
		})
	}
	if fits(commandspec.FlagAll) {
		add(commandspec.FlagAll, func(n, s string) { fs.BoolVarP(&g.all, n, s, false, "follow every page") })
	}
	if fits(commandspec.FlagLimit) {
		add(commandspec.FlagLimit, func(n, s string) { fs.IntVarP(&g.limit, n, s, 0, "stop after N items") })
	}
	if fits(commandspec.FlagYes) {
		add(commandspec.FlagYes, func(n, s string) { fs.BoolVarP(&g.yes, n, s, false, "answer yes to confirmations") })
	}
	add(commandspec.FlagDryRun, func(n, s string) { fs.BoolVarP(&g.dryRun, n, s, false, "print the request and send nothing") })
	if fits(commandspec.FlagShowSecrets) {
		add(commandspec.FlagShowSecrets, func(n, s string) { fs.BoolVarP(&g.showSecrets, n, s, false, "print secret fields unmasked") })
	}
	if fits(commandspec.FlagNoHeaders) && (custom || inv.tableable(c)) {
		add(commandspec.FlagNoHeaders, func(n, s string) { fs.BoolVarP(&g.noHeaders, n, s, false, "tables without a header row") })
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// tableable reports whether a command can print a table: its answer has
// rows (an object, a list of objects, or a configured table source) and
// one of its formats is a table.
func (inv *invocation) tableable(c *commandspec.Command) bool {
	rows := c.SelectPlaceholder != "" || (c.Output != nil && (c.Output.From != "" || len(c.Output.Columns) > 0))
	if !rows {
		return false
	}
	for _, name := range inv.formatNames(c) {
		kind := ""
		if c.Output != nil && c.Output.Define[name] != nil {
			kind = c.Output.Define[name].Kind
		} else if f := inv.list.Output.Formats[name]; f != nil {
			kind = f.Kind
		} else if f, ok := inv.builtinFormats()[name]; ok {
			kind = f.Kind
		}
		if kind == commandspec.FormatTable {
			return true
		}
	}
	return false
}

// groupsRefuseArgs gives every group without a run of its own (a built-in
// such as api or profile) one that refuses a word it does not know with a
// usage error (exit 2), instead of printing help and exiting 0, and prints
// help when given nothing.
func groupsRefuseArgs(c *cobra.Command) {
	for _, sub := range c.Commands() {
		groupsRefuseArgs(sub)
	}
	if c.HasParent() && c.HasSubCommands() && c.RunE == nil && c.Run == nil {
		c.Args = cobra.ArbitraryArgs
		c.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return unknownSub(cmd)
			}
			return cmd.Help()
		}
	}
}

// unknownSub is the usage error for a word a group does not know.
func unknownSub(cmd *cobra.Command) *Error {
	path := cmd.CommandPath()
	return usage("unknown command for %s; run `%s --help` to list them", path, path)
}

// ensureGroups creates the group commands of a command path and returns
// the parent of its leaf. A group with no verb runs its list command.
func (inv *invocation) ensureGroups(root *cobra.Command, name string) (*cobra.Command, error) {
	words := strings.Fields(name)
	parent := root
	path := ""
	for _, w := range words[:len(words)-1] {
		if path != "" {
			path += " "
		}
		path += w
		var found *cobra.Command
		for _, c := range parent.Commands() {
			if c.Name() == w {
				found = c
			}
		}
		if found != nil && !inv.ours[found] {
			return nil, fmt.Errorf("group %q of the list clashes with the app's own command %q; rename the list's commands in a generator hook (m.Field(\"<field>\").Name = ...)", path, found.CommandPath())
		}
		if found == nil {
			found = &cobra.Command{
				Use:     w,
				Short:   "Commands for " + w,
				Aliases: inv.list.Groups[path],
				Args:    cobra.ArbitraryArgs,
			}
			group := found
			found.RunE = func(cmd *cobra.Command, args []string) error {
				for _, c := range group.Commands() {
					if c.Name() == inv.listVerb() && len(args) == 0 {
						return c.RunE(c, args)
					}
				}
				if len(args) > 0 {
					// Never echo the argument (it may be a pasted secret).
					return unknownSub(cmd)
				}
				return cmd.Help()
			}
			parent.AddCommand(found)
			inv.ours[found] = true
		}
		parent = found
	}
	return parent, nil
}

// listVerb is the verb of list queries; a bare group runs it.
func (inv *invocation) listVerb() string {
	if inv.list.ListVerb != "" {
		return inv.list.ListVerb
	}
	return commandspec.DefaultQueryList
}

// commandFor builds the cobra command of one list entry.
func (inv *invocation) commandFor(c *commandspec.Command, leaf string) *cobra.Command {
	use := leaf
	for _, a := range c.Args {
		if a.Positional > 0 {
			p := commandspec.EnvName(a.Name)
			if a.Variadic {
				p += "..."
			}
			use += " " + p
		}
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			use += " " + p
		}
		if c.Custom.Passthrough {
			use += " [-- ARGS...]"
		}
	}
	long := c.Doc
	if long == "" {
		long = c.Summary
	}
	var aliases []string
	for _, al := range c.Aliases {
		aliases = append(aliases, al[strings.LastIndex(al, " ")+1:])
	}
	cmd := &cobra.Command{
		Use:     use,
		Short:   c.Summary,
		Long:    long,
		Aliases: aliases,
		Hidden:  c.Hidden,
		Args:    cobra.ArbitraryArgs,
		Example: indentExamples(c.Examples),
	}
	fs := cmd.Flags()
	inv.valueFlags(fs, c.Values)
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		inv.customFlags(fs, c.Custom)
	} else {
		inv.argFlags(fs, c)
		if c.Output != nil && c.Output.FormatFlag != "" {
			fs.StringP(c.Output.FormatFlag, c.Output.FormatShort, "", "output format (same as -o)")
		}
		if c.Custom != nil && c.Custom.Mode == commandspec.ModeReplace {
			inv.customFlags(fs, c.Custom)
		}
	}
	command := c
	cmd.RunE = func(cc *cobra.Command, args []string) error {
		return inv.runEntry(cc, command, args)
	}
	return cmd
}

func indentExamples(ex []string) string {
	out := make([]string, len(ex))
	for i, e := range ex {
		out[i] = "  " + e
	}
	return strings.Join(out, "\n")
}

// valueFlags mounts the flags of the values a command uses.
func (inv *invocation) valueFlags(fs *pflag.FlagSet, values []string) {
	for _, name := range values {
		v := inv.list.Values[name]
		if v == nil || commandspec.OrDefault(v.Flag, "") == "" || fs.Lookup(*v.Flag) != nil {
			continue
		}
		doc := v.Doc
		if doc == "" {
			doc = name
		}
		fs.StringP(*v.Flag, v.Short, "", doc)
	}
}

// customFlags mounts the flags a custom command declares.
func (inv *invocation) customFlags(fs *pflag.FlagSet, c *commandspec.CustomSpec) {
	for _, name := range sortedKeys(c.Flags) {
		if fs.Lookup(name) != nil {
			continue
		}
		d := c.Flags[name]
		switch d.Type {
		case commandspec.CustomFlagBool:
			fs.BoolP(name, d.Short, false, d.Doc)
		case commandspec.CustomFlagInt:
			fs.IntP(name, d.Short, 0, d.Doc)
		case commandspec.CustomFlagList:
			fs.StringArrayP(name, d.Short, nil, d.Doc)
		default:
			fs.StringP(name, d.Short, "", d.Doc)
		}
	}
}

// argFlags mounts the flags of a generated command's arguments.
func (inv *invocation) argFlags(fs *pflag.FlagSet, c *commandspec.Command) {
	for _, a := range c.Args {
		if a.Flag == "" || a.Positional > 0 || fs.Lookup(a.Flag) != nil {
			continue
		}
		doc := argHelp(a)
		switch {
		case a.Secret:
			fs.Bool(a.Flag+"-stdin", false, "read "+a.Name+" from stdin (secret)")
			fs.String(a.Flag, "", "")
			_ = fs.MarkHidden(a.Flag)
		case a.Bool != nil || a.Invert != nil || (a.Kind == commandspec.ArgBool && !a.List):
			fs.BoolP(a.Flag, a.Short, false, doc)
		case a.List:
			fs.StringArrayP(a.Flag, a.Short, nil, doc)
		case a.Kind == commandspec.ArgInt || a.Kind == commandspec.ArgFloat:
			// The text is parsed later with the other values; the type
			// only names the flag's kind in help ("--limit int").
			fs.VarP(&typedText{kind: a.Kind}, a.Flag, a.Short, doc)
		default:
			fs.StringP(a.Flag, a.Short, "", doc)
		}
		if a.HiddenFlag {
			_ = fs.MarkHidden(a.Flag)
		}
	}
}

func argHelp(a *commandspec.Arg) string {
	doc := a.Doc
	var notes []string
	if a.Needed() {
		notes = append(notes, "required")
	}
	if len(a.Choices) > 0 {
		notes = append(notes, "one of "+strings.Join(a.Choices, "|"))
	}
	if a.File {
		notes = append(notes, "a file path, or - for stdin")
	}
	if a.Kind == commandspec.ArgObject || a.Kind == commandspec.ArgJSON {
		notes = append(notes, "JSON, @file or -")
	}
	if len(notes) > 0 {
		if doc != "" {
			doc += " "
		}
		doc += "(" + strings.Join(notes, "; ") + ")"
	}
	return doc
}

// flagValueInError matches pflag's `invalid argument "VALUE" for` so a flag
// error never echoes a value.
var flagValueInError = regexp.MustCompile(`invalid argument ".*" for`)

func safeFlagError(err error) string {
	return flagValueInError.ReplaceAllString(err.Error(), "invalid value for")
}

// typedText is a string flag whose help names another kind (int, float):
// the runner parses the text with the rest of the values, so a wrong value
// is a usage error that names the flag, but help still says "int".
type typedText struct {
	text string
	kind string
}

func (t *typedText) String() string     { return t.text }
func (t *typedText) Set(v string) error { t.text = v; return nil }
func (t *typedText) Type() string       { return t.kind }

// flagText is the text of a string-like flag: a plain string flag or a
// typedText one ("" for any other kind or a missing flag).
func flagText(fs *pflag.FlagSet, name string) string {
	fl := fs.Lookup(name)
	if fl == nil {
		return ""
	}
	if _, ok := fl.Value.(*typedText); ok || fl.Value.Type() == "string" {
		return fl.Value.String()
	}
	return ""
}
