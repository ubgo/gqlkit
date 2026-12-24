package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// mount adds the list's commands, their groups and the built-ins under the
// app's root, and checks that nothing clashes with the app's own commands
// and flags.
func (inv *invocation) mount(root *cobra.Command) error {
	l := inv.list
	var errs []string
	kids := commandTree{}
	for _, c := range l.Commands {
		parent, err := inv.ensureGroups(kids, root, c.Name)
		if err != nil {
			if !slices.Contains(errs, err.Error()) { // once for the whole group
				errs = append(errs, err.Error())
			}
			continue
		}
		leaf := c.Name[strings.LastIndex(c.Name, " ")+1:]
		if clash := kids.named(parent, leaf, nil); clash != nil {
			errs = append(errs, fmt.Sprintf("command %q of the list clashes with the app's own command %q; rename it in a generator hook (m.Field(\"<field>\").Name = ...)", c.Name, clash.CommandPath()))
			continue
		}
		if clash, word := inv.appsOwn(kids, parent, c.Aliases); clash != nil {
			errs = append(errs, fmt.Sprintf("alias %q of the list's command %q clashes with the app's own command %q; drop it in a generator hook (m.Field(\"<field>\").Aliases)", word, c.Name, clash.CommandPath()))
			continue
		}
		cc := inv.commandFor(c, leaf)
		if err := inv.translationFlags(root, cc, c); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		kids.add(parent, cc)
		inv.specOf[cc] = c
		inv.commandOf[c] = cc
		inv.generated[cc] = true
	}
	// A bare group runs its list command, so it takes that command's own
	// flags and translation flags too (`order -p demo -o json`), under the
	// same names and clash rule as on the list command.
	for _, p := range l.MountPoints() {
		cc := inv.commandOf[p.Command]
		if !p.Bare || cc == nil { // nil: refused above
			continue
		}
		group := cc.Parent()
		inv.ownCommandFlags(group, p.Command, true)
		inv.groupList[group] = p.Command
		if err := inv.translationFlags(root, group, p.Command); err != nil {
			errs = append(errs, err.Error())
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
	inv.hideEmptyGroups()
	// A flag the app set Everywhere goes on the rest of the tree too.
	inv.mountEverywhere(root)
	inv.takeOnce(root)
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

// commandTree finds the subcommands of each command by the words they answer
// to while a list is mounted: cobra sorts all of them anew after each one
// that is added.
type commandTree map[*cobra.Command]map[string][]*cobra.Command

func (t commandTree) kidsOf(parent *cobra.Command) map[string][]*cobra.Command {
	kids, ok := t[parent]
	if !ok {
		kids = map[string][]*cobra.Command{}
		t[parent] = kids
		for _, c := range parent.Commands() {
			t.answer(parent, c)
		}
	}
	return kids
}

// answer adds the words that c, a subcommand of parent, answers to.
func (t commandTree) answer(parent, c *cobra.Command) {
	for _, w := range append([]string{c.Name()}, c.Aliases...) {
		t[parent][w] = append(t[parent][w], c)
	}
}

// named is the first of parent's subcommands that answer to a word and pass
// ok (nil: any).
func (t commandTree) named(parent *cobra.Command, word string, ok func(*cobra.Command) bool) *cobra.Command {
	for _, c := range t.kidsOf(parent)[word] {
		if ok == nil || ok(c) {
			return c
		}
	}
	return nil
}

// add makes c a subcommand of parent.
func (t commandTree) add(parent, c *cobra.Command) {
	t.kidsOf(parent)
	parent.AddCommand(c)
	t.answer(parent, c)
}

// appsOwn is the app's own subcommand of parent that answers to one of the
// words, by its name or an alias, and that word: cobra would run it and
// never the list's.
func (inv *invocation) appsOwn(kids commandTree, parent *cobra.Command, words []string) (*cobra.Command, string) {
	for _, w := range words {
		if c := kids.named(parent, w, func(c *cobra.Command) bool { return !inv.ours[c] && !inv.generated[c] }); c != nil {
			return c, w
		}
	}
	return nil, ""
}

// ensureGroups creates the group commands of a command path and returns
// the parent of its leaf. A group with no verb runs its list command.
func (inv *invocation) ensureGroups(kids commandTree, root *cobra.Command, name string) (*cobra.Command, error) {
	words := strings.Fields(name)
	parent := root
	path := ""
	for _, w := range words[:len(words)-1] {
		if path != "" {
			path += " "
		}
		path += w
		found := kids.named(parent, w, func(c *cobra.Command) bool { return c.Name() == w && inv.ours[c] })
		if found == nil {
			if clash, _ := inv.appsOwn(kids, parent, []string{w}); clash != nil {
				return nil, fmt.Errorf("group %q of the list clashes with the app's own command %q; rename the list's commands in a generator hook (m.Field(\"<field>\").Name = ...)", path, clash.CommandPath())
			}
			if clash, word := inv.appsOwn(kids, parent, inv.list.Groups[path]); clash != nil {
				return nil, fmt.Errorf("alias %q of the list's group %q clashes with the app's own command %q; drop it in a generator hook (m.Groups)", word, path, clash.CommandPath())
			}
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
					return unknownCommand(specText(cmd.CommandPath()), userWord(args[0]))
				}
				return cmd.Help()
			}
			kids.add(parent, found)
			inv.ours[found] = true
		}
		parent = found
	}
	return parent, nil
}

// groupsRefuseArgs gives every group without a run of its own (the
// runner's api, cobra's completion, a group of the app's such as profile)
// one that refuses a word it does not know with a usage error (exit 2),
// instead of printing help and exiting 0, and prints help when given
// nothing. Mount calls it, and Run again for what was added after Mount.
func groupsRefuseArgs(c *cobra.Command) {
	for _, sub := range c.Commands() {
		groupsRefuseArgs(sub)
	}
	if c.HasParent() && c.HasSubCommands() && c.RunE == nil && c.Run == nil {
		if c.Annotations == nil {
			c.Annotations = map[string]string{}
		}
		c.Annotations[refusesWords] = "yes"
		c.Args = cobra.ArbitraryArgs
		c.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return unknownCommand(specText(cmd.CommandPath()), userWord(args[0]))
			}
			return cmd.Help()
		}
	}
}

// refusesWords is the annotation groupsRefuseArgs puts on a group whose
// run it set: a word under it is an unknown command.
const refusesWords = "gqlkit-commands/refuses-words"

// unknownVerb refuses a word that a group does not know (`todo creat
// --text hello`) before cobra reads any flag: the group's own flags (its
// list command's, when the bare group runs one) are not the ones the
// person meant, so "unknown flag --text" would send them to the wrong
// command. It applies to the list's groups and to every group
// groupsRefuseArgs gave a run (the runner's api, cobra's completion, the
// app's own); a group of the app's with a run of its own, and the root
// (cobra refuses its unknown words first), are left alone. cmd is the
// group of a refused word.
func (inv *invocation) unknownVerb(root *cobra.Command, args []string) (*cobra.Command, error) {
	if len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		return nil, nil
	}
	g, rest, err := root.Find(args)
	if err != nil || g == nil || g == root || !g.HasSubCommands() || !inv.ours[g] && g.Annotations[refusesWords] == "" {
		return nil, nil
	}
	if w := firstWord(g, rest); w != "" {
		if err := inv.admitSwitchWords(g); err != nil {
			return g, err // `todo --json false`: no command's name
		}
		return g, unknownCommand(specText(g.CommandPath()), userWord(w))
	}
	return nil, nil
}

// firstWord is the first word of args that is no flag and no flag's
// value, read the way cobra finds a command's words: a flag of c that is
// not a switch takes the next word, and so does a flag c does not have;
// "--" ends the search.
func firstWord(c *cobra.Command, args []string) string {
	c.InitDefaultHelpFlag()
	takesValue := func(f *pflag.Flag) bool { return f == nil || f.NoOptDefVal == "" }
	for i := 0; i < len(args); i++ {
		s := args[i]
		switch {
		case s == "--":
			return ""
		case strings.HasPrefix(s, "--"):
			if !strings.Contains(s, "=") && takesValue(lookupFlag(c, s[2:], "")) {
				i++
			}
		case strings.HasPrefix(s, "-"):
			if len(s) == 2 && takesValue(lookupFlag(c, "", s[1:])) {
				i++
			}
		default:
			return s
		}
	}
	return ""
}

// lookupFlag is c's flag of a name or a short form, its own or inherited.
func lookupFlag(c *cobra.Command, name, short string) *pflag.Flag {
	in := func(fs *pflag.FlagSet) *pflag.Flag {
		if name != "" {
			return fs.Lookup(name)
		}
		return fs.ShorthandLookup(short)
	}
	// Every word of a command line is looked up, and InheritedFlags reads
	// all the flags of c each time.
	if f := in(c.Flags()); f != nil {
		return f
	}
	for p := c; p != nil; p = p.Parent() {
		if f := in(p.PersistentFlags()); f != nil {
			return f
		}
	}
	return in(pflag.CommandLine) // which cobra adds to the root when it runs
}

// hideEmptyGroups hides each group of the list whose every command is
// hidden (a group of hidden groups too: List.GroupPaths): help would list
// a group with nothing in it. Its commands still run.
func (inv *invocation) hideEmptyGroups() {
	visible := map[string]bool{}
	for _, path := range inv.list.GroupPaths() {
		visible[path] = true
	}
	above := inv.app.root.CommandPath() + " "
	for g := range inv.ours {
		g.Hidden = !visible[strings.TrimPrefix(g.CommandPath(), above)]
	}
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
	if c.Custom == nil || c.Custom.Mode != commandspec.ModeAdd {
		cmd.ValidArgsFunction = completeWords(c)
	}
	inv.ownCommandFlags(cmd, c, false)
	command := c
	cmd.RunE = func(cc *cobra.Command, args []string) error {
		return inv.runEntry(cc, command, args)
	}
	return cmd
}

// ownCommandFlags mounts a list command's own flags on cmd (the command,
// or the bare group that runs it, group): its values', its arguments', its
// format flag and its custom flags, with completion of their choices.
func (inv *invocation) ownCommandFlags(cmd *cobra.Command, c *commandspec.Command, group bool) {
	fs := cmd.Flags()
	facts := commandspec.FactsOf(inv.list, c)
	inv.valueFlags(fs, facts)
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		inv.customFlags(fs, c)
	} else {
		inv.argFlags(fs, facts, group)
		if f, ok := commandspec.CommandFormatFlag(inv.list, c); ok {
			fs.StringP(f.Name, f.Short, "", f.Doc())
			inv.completeValues(cmd, f.Name, f.Formats)
		}
		if c.Custom != nil {
			inv.customFlags(fs, c)
		}
	}
	inv.completeChoices(cmd, facts)
}

// completeChoices lets shell completion offer an argument's choices (an
// enum's values), those of a value where it fills one, and a custom flag's.
func (inv *invocation) completeChoices(cmd *cobra.Command, c *commandspec.CommandFacts) {
	for _, a := range c.Args {
		if len(a.Choices) == 0 || a.Switch() || a.Flag == "" || cmd.Flags().Lookup(a.Flag) == nil {
			continue
		}
		inv.completeValues(cmd, a.Flag, a.Choices)
	}
	for _, name := range c.Values {
		if v := inv.list.Values[name]; v != nil && cmd.Flags().Lookup(commandspec.OrDefault(v.Flag, "")) != nil {
			if t := commandspec.ValueTakes(c, name); t != nil && len(t.Choices) > 0 {
				inv.completeValues(cmd, *v.Flag, t.Choices)
			}
		}
	}
	if c.Custom == nil {
		return
	}
	for _, name := range sortedKeys(c.Custom.Flags) {
		if d := c.Custom.Flags[name]; len(d.Choices) > 0 && cmd.Flags().Lookup(name) != nil {
			inv.completeValues(cmd, name, d.Choices)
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
