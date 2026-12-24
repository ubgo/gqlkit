package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// describeCommand prints what the generator wrote about the commands.
func (a *App) describeCommand() *cobra.Command {
	var llms, compact bool
	cmd := &cobra.Command{
		Use: "describe [COMMAND]", Short: "Describe the commands for programs and agents",
		Args: AnyWords(), ValidArgsFunction: a.completeCommand,
	}
	cmd.Flags().BoolVar(&compact, "json", false, "compact JSON")
	if a.set.Llms != nil {
		cmd.Flags().BoolVar(&llms, "llms", false, "the llms.txt page")
	}
	cmd.RunE = func(_ *cobra.Command, words []string) error {
		if err := a.run.newCtx(cmd).ready(); err != nil {
			return err
		}
		if llms {
			if compact || len(words) > 0 {
				return usage("--llms prints one whole page; it takes no COMMAND and no --json")
			}
			_, err := a.run.out.Write(a.set.Llms)
			return err
		}
		v, err := a.described(words)
		if err != nil {
			return err
		}
		return JSON.f.Write(a.run.out, v, output.Options{Pretty: a.terminal().Out && !compact})
	}
	return cmd
}

// described is the whole description, or with the words of a command or a group
// only the commands under that name. The generator cannot know the flags of the
// app's root, so they are added here.
func (a *App) described(words []string) (any, error) {
	v, err := output.Decode(a.set.Describe)
	all, ok := v.(*output.Object)
	if err != nil || !ok {
		return nil, internal("the description of the commands is no JSON")
	}
	if a.opts.Version != "" {
		all.Set("version", a.opts.Version)
	}
	var own []any
	a.root.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		flag := &output.Object{}
		flag.Set("flag", f.Name)
		if f.Shorthand != "" {
			flag.Set("short", f.Shorthand)
		}
		flag.Set("kind", f.Value.Type())
		flag.Set("doc", f.Usage)
		own = append(own, flag)
	})
	if own != nil {
		all.Set("appFlags", own)
	}
	if len(words) == 0 {
		return all, nil
	}
	cmd, rest, err := a.root.Find(words)
	if err != nil || len(rest) > 0 {
		return nil, unknownCommand(cmd, append(rest, words...)[0])
	}
	name := a.nameOf(cmd)
	list, _ := all.Values["commands"].([]any)
	list = slices.DeleteFunc(list, func(c any) bool {
		one, _ := c.(*output.Object)
		is, _ := one.Values["name"].(string)
		return is != name && !strings.HasPrefix(is, name+" ")
	})
	if len(list) == 0 {
		return nil, usage("%s is not one of the described commands; see its --help", name)
	}
	all.Set("commands", list)
	return all, nil
}

// completeCommand offers the shell the next word of the described commands
// under the words given.
func (a *App) completeCommand(_ *cobra.Command, words []string, _ string) (out []cobra.Completion, _ cobra.ShellCompDirective) {
	v, _ := a.described(words)
	all, _ := v.(*output.Object)
	if all == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	list, _ := all.Values["commands"].([]any)
	for _, c := range list {
		one, _ := c.(*output.Object)
		name, _ := one.Values["name"].(string)
		if path := strings.Fields(name); len(path) > len(words) { // an alias is one word too
			out = append(out, path[len(words)])
		}
	}
	slices.Sort(out)
	return slices.Compact(out), cobra.ShellCompDirectiveNoFileComp
}
