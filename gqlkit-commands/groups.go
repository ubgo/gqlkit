package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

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
		inv.generated[cc] = true
	}
	// A bare group runs its list command, so it takes that command's own
	// flags and translation flags too (`order -p demo -o json`), under the
	// same names and clash rule as on the list command.
	for group := range inv.ours {
		for _, sub := range group.Commands() {
			if c := specOf[sub]; c != nil && sub.Name() == inv.listVerb() {
				inv.ownCommandFlags(group, c)
				inv.groupList[group] = c
				if err := inv.translationFlags(root, group, c); err != nil {
					errs = append(errs, err.Error())
				}
			}
		}
	}
	builtins, err := inv.builtins()
	if err != nil {
		errs = append(errs, err.Error())
	}
	for _, b := range builtins {
		if clash := childNamed(root, b.Name()); clash != nil {
			errs = append(errs, fmt.Sprintf("built-in %q clashes with the app's own command; turn it off with List.Agents in a generator hook", b.Name()))
			continue
		}
		root.AddCommand(b)
		inv.builtinCmds[b] = true
	}
	groupsRefuseArgs(root)
	inv.hideEmptyGroups(root)
	// A flag the app set Everywhere goes on the rest of the tree too.
	inv.mountEverywhere(root)
	if len(errs) > 0 {
		return fmt.Errorf(errPrefix+"%s", strings.Join(errs, "; "))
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
				Short:   inv.list.GroupSummary(path),
				Aliases: inv.list.Groups[path],
				Args:    cobra.ArbitraryArgs,
			}
			group := found
			found.RunE = func(cmd *cobra.Command, args []string) error {
				if c := inv.groupList[group]; c != nil && len(args) == 0 {
					// The flags were parsed on the group.
					return inv.runEntry(cmd, c, args)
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

// hideEmptyGroups hides each group of the list whose every command is
// hidden (a group of hidden groups too): help would list a group with
// nothing in it. Its commands still run.
func (inv *invocation) hideEmptyGroups(c *cobra.Command) {
	for _, sub := range c.Commands() {
		inv.hideEmptyGroups(sub)
	}
	if !inv.ours[c] || !c.HasSubCommands() {
		return
	}
	for _, sub := range c.Commands() {
		if !sub.Hidden {
			return
		}
	}
	c.Hidden = true
}

// unknownSub is the usage error for a word a group does not know.
func unknownSub(cmd *cobra.Command) *Error {
	path := cmd.CommandPath()
	return usage("unknown command for %s; run `%s --help` to list them", path, path)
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
	long := c.Doc
	if long == "" {
		long = c.Summary
	}
	var aliases []string
	for _, al := range c.Aliases {
		aliases = append(aliases, al[strings.LastIndex(al, " ")+1:])
	}
	cmd := &cobra.Command{
		Use:     commandspec.Usage(leaf, c),
		Short:   c.Summary,
		Long:    long,
		Aliases: aliases,
		Hidden:  c.Hidden,
		Args:    cobra.ArbitraryArgs,
		Example: indentExamples(c.Examples),
	}
	inv.ownCommandFlags(cmd, c)
	command := c
	cmd.RunE = func(cc *cobra.Command, args []string) error {
		return inv.runEntry(cc, command, args)
	}
	return cmd
}

// ownCommandFlags mounts a list command's own flags on cmd (the command,
// or the bare group that runs it): its values', its arguments', its format
// flag and its custom flags, with completion of their choices.
func (inv *invocation) ownCommandFlags(cmd *cobra.Command, c *commandspec.Command) {
	fs := cmd.Flags()
	inv.valueFlags(fs, c.Values)
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		inv.customFlags(fs, c.Custom)
	} else {
		inv.argFlags(fs, c)
		if c.Output != nil && c.Output.FormatFlag != "" {
			fs.StringP(c.Output.FormatFlag, c.Output.FormatShort, "", "output format (same as -o)")
		}
		if c.Custom != nil {
			inv.customFlags(fs, c.Custom)
		}
	}
	completeChoices(cmd, c)
}

// completeChoices lets shell completion offer an argument's choices (an
// enum's values) and a custom flag's Choices for their flags.
func completeChoices(cmd *cobra.Command, c *commandspec.Command) {
	for _, a := range c.Args {
		if len(a.Choices) == 0 || a.Flag == "" || a.Positional > 0 || cmd.Flags().Lookup(a.Flag) == nil {
			continue
		}
		_ = cmd.RegisterFlagCompletionFunc(a.Flag, cobra.FixedCompletions(a.Choices, cobra.ShellCompDirectiveNoFileComp))
	}
	if c.Custom == nil {
		return
	}
	for _, name := range sortedKeys(c.Custom.Flags) {
		if d := c.Custom.Flags[name]; len(d.Choices) > 0 && cmd.Flags().Lookup(name) != nil {
			_ = cmd.RegisterFlagCompletionFunc(name, cobra.FixedCompletions(d.Choices, cobra.ShellCompDirectiveNoFileComp))
		}
	}
}

func indentExamples(ex []string) string {
	out := make([]string, len(ex))
	for i, e := range ex {
		out[i] = "  " + e
	}
	return strings.Join(out, "\n")
}
