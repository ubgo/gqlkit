package commands

import (
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// describeCommand is `describe [--json|--llms] [COMMAND]`.
func (inv *invocation) describeCommand() *cobra.Command {
	var asJSON, llms bool
	cmd := &cobra.Command{
		Use:   "describe [COMMAND]",
		Short: "Describe every command (or one) for people and AI agents",
		Long:  "Describe every command, or one. --json prints a machine-readable description (flags, values, output, paging, exit codes); --llms prints the llms.txt page.",
		Args:  cobra.ArbitraryArgs,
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
	if llms {
		_, err := io.WriteString(inv.app.out, commandspec.LlmsWith(l, commandspec.LlmsOptions{Flags: inv.app.opts.Flags, ClashPrefix: inv.app.clashPrefix, Gaps: inv.flagGaps(), MaskAll: inv.forceMask()}))
		return err
	}
	if name != "" {
		c := inv.findCommand(name)
		if c == nil {
			return usage("no command %q; run `%s describe` for the list", name, l.App.Name)
		}
		out := newObject()
		out.Set("app", l.App.Name)
		out.Set("version", inv.app.opts.Version)
		out.Set("command", inv.describeOne(c))
		out.Set("exitCodes", inv.exitCodes())
		return inv.describeWrite(out, asJSON)
	}
	out := newObject()
	out.Set("app", l.App.Name)
	out.Set("version", inv.app.opts.Version)
	out.Set("summary", l.App.Summary)
	var globals []any
	gaps := inv.flagGaps()
	for _, f := range commandspec.TranslationFlagList(inv.app.opts.Flags) {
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
	var cmds []any
	for _, c := range l.Commands {
		cmds = append(cmds, inv.describeOne(c))
	}
	out.Set("commands", cmds)
	out.Set("exitCodes", inv.exitCodes())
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

// findCommand finds a command by name or alias path.
func (inv *invocation) findCommand(name string) *commandspec.Command {
	for _, c := range inv.list.Commands {
		if c.Name == name {
			return c
		}
		group := ""
		if i := strings.LastIndex(c.Name, " "); i >= 0 {
			group = c.Name[:i] + " "
		}
		for _, a := range c.Aliases {
			if a == name || group+a == name {
				return c
			}
		}
	}
	return nil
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
	positional, flags := inv.describeInput(c)
	if positional != nil {
		o.Set("positional", positional)
	}
	o.Set("flags", flags)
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
// and its flags.
func (inv *invocation) describeInput(c *commandspec.Command) (positional, flags []any) {
	flags = []any{}
	for _, a := range c.Args {
		if a.Positional > 0 {
			positional = append(positional, a.Name)
		} else if f := inv.describeArg(a); f != nil {
			flags = append(flags, f)
		}
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			positional = append(positional, p)
		}
		if c.Custom.MoreArgs {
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
	return positional, append(flags, inv.clashFlags(c)...)
}

// describeArg is the flag of an argument; nil when no flag gives it.
func (inv *invocation) describeArg(a *commandspec.Arg) *output.Object {
	if a.Flag == "" && a.Global == "" {
		return nil
	}
	f := newObject()
	switch {
	case a.Global != "":
		// The runner's flag fills it (the page size of a paged command),
		// under the name the app chose.
		name, _, on := inv.flag(a.Global)
		if !on {
			return nil
		}
		f.Set("flag", name)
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
	f.Set("kind", a.Kind)
	if a.List {
		f.Set("list", true)
	}
	if a.Needed() {
		f.Set("required", true)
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
		// The runner's --limit (stop after N items) fills the page size;
		// the API's text is about one page.
		f.Set("doc", limitHelp)
	case a.Doc != "":
		f.Set("doc", a.Doc)
	}
	return f
}

// describeOutput is how a command prints: its formats, columns and secret
// fields.
func (inv *invocation) describeOutput(c *commandspec.Command) *output.Object {
	o := newObject()
	o.Set("formats", commandspec.FormatNames(inv.list, c))
	if c.Output != nil && len(c.Output.Columns) > 0 {
		o.Set("columns", c.Output.Columns)
	}
	if c.Output != nil && c.Output.FormatFlag != "" {
		o.Set("formatFlag", c.Output.FormatFlag)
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

// clashFlags are the translation flags this command takes under the clash
// name (--cli-output where an API argument owns --output), read from the
// mounted command: each with the runner flag it stands for.
func (inv *invocation) clashFlags(c *commandspec.Command) []any {
	cc, rest, err := inv.app.root.Find(strings.Fields(c.Name))
	if err != nil || cc == nil || len(rest) > 0 || cc == inv.app.root {
		return nil
	}
	var out []any
	for _, key := range commandspec.GlobalFlagValues {
		name, _, on := inv.flag(key)
		if !on {
			continue
		}
		pf := cc.LocalNonPersistentFlags().Lookup(inv.app.clashPrefix + name)
		if pf == nil {
			continue
		}
		f := newObject()
		f.Set("flag", pf.Name)
		f.Set("runner", name)
		f.Set("doc", pf.Usage)
		out = append(out, f)
	}
	return out
}
