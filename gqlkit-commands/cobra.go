package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// What cobra brings itself, held to the rules of the other commands.

// cobraBuiltins adds cobra's help and completion now, so that --yes on every
// command is on them too, and makes them and every group refuse a word that is no
// command: cobra prints a help page for it and exits 0.
func (a *App) cobraBuiltins() {
	a.root.InitDefaultHelpCmd()
	a.root.InitDefaultCompletionCmd(a.run.args...)
	for _, c := range a.root.Commands() {
		each(c, func(c *cobra.Command) { // a group, completion or one the app added after Mount
			if !c.Runnable() && c.HasSubCommands() {
				c.Args, c.RunE = Words(0), func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
			}
		})
	}
}

// completes says what the shell offers for a command, and no file names where it
// takes none. cobra keeps that for the life of the process, and the app with it,
// so it is called only when a shell asks.
func completes(c *cobra.Command) {
	files := false
	c.Flags().VisitAll(func(f *pflag.Flag) {
		var choices []string
		switch v := f.Value.(type) {
		case *entry:
			choices = v.choices
			if v.stdin != nil {
				files = true
				return
			}
		case *ownFlag:
			choices = v.choices
		}
		if f.Name == "file" && choices == nil {
			return // of api graphql
		}
		// It fails where the app has said what to offer.
		_ = c.RegisterFlagCompletionFunc(f.Name, cobra.FixedCompletions(choices, cobra.ShellCompDirectiveNoFileComp))
	})
	takesWords := strings.Contains(c.Use, " ")
	if c.ValidArgsFunction == nil && (!files || !takesWords) {
		c.ValidArgsFunction = cobra.NoFileCompletions
	}
}

// CompleteWords offers the shell the choices of a command's words, which are
// the flags that read them. After the last word it offers nothing.
func CompleteWords(words ...interface{ word() *entry }) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		i := min(len(args), len(words)-1)
		switch e := words[i].word(); {
		case len(args) > i && !e.list:
			return nil, cobra.ShellCompDirectiveNoFileComp
		case e.stdin != nil: // it takes a file
			return nil, cobra.ShellCompDirectiveDefault
		default:
			return e.choices, cobra.ShellCompDirectiveNoFileComp
		}
	}
}

// completesLetter answers the shell for a long flag of one letter, --x of an
// API's argument x: cobra looks it up as the short form of another flag.
func (a *App) completesLetter(args []string) bool {
	if len(args) < 3 {
		return false
	}
	flag, typed, given := strings.Cut(args[len(args)-1], "=")
	if !given {
		flag, typed = args[len(args)-2], args[len(args)-1]
	}
	name, long := strings.CutPrefix(flag, "--")
	if !long || len(name) != 1 {
		return false
	}
	cmd, _, err := a.root.Find(args[1 : len(args)-1])
	if err != nil {
		return false
	}
	offer, known := cmd.GetFlagCompletionFunc(name)
	if f := cmd.Flags().Lookup(name); !known || f == nil || f.NoOptDefVal != "" {
		return false
	}
	values, directive := offer(cmd, nil, typed)
	for _, v := range values {
		_, _ = fmt.Fprintln(a.run.out, v)
	}
	_, _ = fmt.Fprintf(a.run.out, ":%d\n", directive)
	return true
}
