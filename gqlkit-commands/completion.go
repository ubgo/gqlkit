package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// completionRequest reports whether args ask for shell completion.
func completionRequest(args []string) bool {
	return len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd)
}

// prepareCompletion sets the commands up for a completion request.
func (inv *invocation) prepareCompletion(root *cobra.Command) {
	for _, register := range inv.completions {
		register()
	}
	inv.completions = nil
	inv.noFileCompletion(root)
	for _, o := range inv.onces {
		o.parsedAgain = true
	}
}

// refuseCompletion answers a request whose words cobra cannot read, and
// reports whether it did.
func (inv *invocation) refuseCompletion(root *cobra.Command, words []string) bool {
	if len(words) == 0 {
		return false // cobra's own usage error
	}
	cmd, err := completionRefusal(root, words)
	if err != nil {
		inv.completionFailed(cmd, err)
	}
	return err != nil
}

// noFileCompletion tells the shell not to offer file names for a flag the
// runner mounted that takes no file: an argument of any kind but a file,
// JSON or input object (date and time ones included), a value, a custom
// flag that is no plain string or list, every translation flag and
// describe's. A flag that already completes (choices, -o's formats)
// keeps its own. The app's own flags are left alone. Run calls it only
// for a completion request.
func (inv *invocation) noFileCompletion(root *cobra.Command) {
	app := root.PersistentFlags()
	walkCommands(root, func(cc *cobra.Command) {
		runner := inv.mounted[cc]
		ours := inv.specOf[cc] != nil || inv.groupList[cc] != nil || inv.builtinCmds[cc] || inv.builtinCmds[cc.Parent()]
		if !ours && runner == nil {
			return
		}
		cc.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == commandspec.FlagHelp || f.Value.Type() == "bool" || app.Lookup(f.Name) != nil {
				return
			}
			if !ours && !slices.Contains(mapValues(runner), f.Name) {
				return
			}
			if inv.takesFile(cc, f.Name) {
				return
			}
			registerCompletion(cc, f.Name, cobra.NoFileCompletions)
		})
	})
}

// mapValues are a map's values.
func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// takesFile reports whether a flag the runner mounted on cc takes a file
// path, so shell completion offers file names: a File argument, a JSON or
// input-object argument (a path, @path or -), api graphql's --file, and a
// custom command's string or list flag without choices (the runner cannot
// tell it is no path).
func (inv *invocation) takesFile(cc *cobra.Command, flag string) bool {
	if inv.builtinCmds[cc.Parent()] && cc.Name() == "graphql" {
		return flag == commandspec.APIFlagFile
	}
	c := inv.specOf[cc]
	if c == nil {
		c = inv.groupList[cc]
	}
	if c == nil {
		return false
	}
	for _, a := range c.Args {
		if a.Flag == flag {
			return fileKind(a)
		}
	}
	if c.Custom != nil {
		if d := c.Custom.Flags[flag]; d != nil {
			return (d.Type == commandspec.CustomFlagString || d.Type == commandspec.CustomFlagList) && len(d.Choices) == 0
		}
	}
	return false
}

// fileKind reports whether an argument's value may be a file path.
func fileKind(a *commandspec.Arg) bool {
	return !a.Switch() && (a.File || a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject)
}

// completeWords is a list command's completion of its positional words:
// file names only where the word at that place takes a file. A command
// with no positional argument keeps cobra's default.
func completeWords(c *commandspec.Command) cobra.CompletionFunc {
	positional := positionals(c)
	if len(positional) == 0 {
		return nil
	}
	return func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		i := min(len(args), len(positional)-1)
		if a := positional[i]; (len(args) < len(positional) || a.Variadic) && fileKind(a) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

// completeCommandPath is describe's completion of COMMAND: the commands
// under the words given so far, as help lists them.
func completeCommandPath(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	root := cmd.Root()
	parent, rest, err := root.Find(args)
	if err != nil || len(rest) > 0 || (parent == root && len(args) > 0) {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []cobra.Completion
	for _, sub := range parent.Commands() {
		if !sub.Hidden && strings.HasPrefix(sub.Name(), toComplete) {
			out = append(out, cobra.CompletionWithDesc(sub.Name(), sub.Short))
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}
