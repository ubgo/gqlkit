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
// reports whether it did. words are the request's as cobra can complete
// them.
func (inv *invocation) refuseCompletion(root *cobra.Command, args []string) (words []string, refused bool) {
	if len(args) < 2 {
		return args, false // cobra's own usage error
	}
	cmd, typed, err := completionRefusal(root, args[1:])
	if err != nil {
		inv.completionFailed(cmd, err)
		return args, true
	}
	if typed == nil || len(typed.Name) != 1 {
		return args, false
	}
	return letterFlag(cmd, typed, args), false
}

// letterFlag has cobra complete the value of a flag whose long name is one
// letter: cobra takes a name of one letter for a short flag, so it finds
// none, or another flag's. The value is asked of a copy under a name no
// flag can have.
func letterFlag(cmd *cobra.Command, f *pflag.Flag, args []string) []string {
	long := f.Name + " value"
	if cmd.Flags().Lookup(long) == nil {
		cmd.Flags().AddFlag(&pflag.Flag{Name: long, Value: f.Value, NoOptDefVal: f.NoOptDefVal, Annotations: f.Annotations, Hidden: true})
	}
	if complete, ok := cmd.GetFlagCompletionFunc(f.Name); ok {
		registerCompletion(cmd, long, complete)
	}
	last := len(args) - 1
	value, joined := strings.CutPrefix(args[last], "--"+f.Name+"=")
	if !joined {
		last--
	}
	return append(slices.Clone(args[:last]), "--"+long+"="+value)
}

// noFileCompletion tells the shell not to offer file names for a flag the
// runner mounted that takes no file: an argument of any kind but a file,
// JSON or input object (date and time ones included), a value of one, a custom
// flag that is no plain string or list, every translation flag and
// describe's; nor after a command or group that takes no word. A flag that already completes (choices, -o's formats)
// keeps its own. The app's own flags are left alone. Run calls it only
// for a completion request.
func (inv *invocation) noFileCompletion(root *cobra.Command) {
	app := root.PersistentFlags()
	walkCommands(root, func(cc *cobra.Command) {
		runner := inv.mounted[cc]
		ours := inv.specOf[cc] != nil || inv.groupList[cc] != nil || inv.builtinCmds[cc] || inv.builtinCmds[cc.Parent()]
		if !ours && runner == nil && !inv.ours[cc] {
			return
		}
		if cc.ValidArgsFunction == nil && (inv.ours[cc] || inv.builtinCmds[cc] || inv.builtinCmds[cc.Parent()] || takesNoWord(inv.specOf[cc])) {
			cc.ValidArgsFunction = cobra.NoFileCompletions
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
// input-object argument (a path, @path or -), a value that fills one, api graphql's --file, and a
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
	for _, name := range c.Values {
		if v := inv.list.Values[name]; v != nil && commandspec.OrDefault(v.Flag, "") == flag {
			t := commandspec.ValueTakes(commandspec.FactsOf(inv.list, c), name)
			return t != nil && fileKind(t)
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
// its choices (an enum's values) as its flag's completion offers them, and
// file names only where the word at that place takes a file, so none after
// a command that takes no word.
func completeWords(c *commandspec.Command) cobra.CompletionFunc {
	positional := positionals(c)
	return func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(positional) > 0 {
			a := positional[min(len(args), len(positional)-1)]
			switch {
			case len(args) >= len(positional) && !a.Variadic:
			case fileKind(a):
				return nil, cobra.ShellCompDirectiveDefault
			case !a.Switch():
				return a.Choices, cobra.ShellCompDirectiveNoFileComp
			}
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

// takesNoWord reports whether a command the app adds takes no word: the
// runner refuses one. What a word of the others is, only the app knows.
func takesNoWord(c *commandspec.Command) bool {
	return c != nil && c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd &&
		len(c.Custom.Positional) == 0 && !c.Custom.MoreArgs && !c.Custom.Passthrough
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
