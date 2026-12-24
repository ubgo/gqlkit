package commands

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// What cobra brings itself, held to the rules of the other commands.

// cobraBuiltins adds cobra's help and completion now, so that --yes on every
// command is on them too, and makes both refuse a word that is no command:
// cobra prints a help page for it and exits 0.
func (a *App) cobraBuiltins() {
	a.root.InitDefaultHelpCmd()
	a.root.InitDefaultCompletionCmd(a.run.args...)
	for _, c := range a.root.Commands() {
		switch {
		case c.Name() == "completion" && c.RunE == nil && c.Run == nil:
			c.Args, c.RunE = Words(0), func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
		case c.Name() == "help" && c.Run != nil && c.RunE == nil:
			show := c.Run
			c.RunE = func(cmd *cobra.Command, words []string) error {
				if _, rest, err := a.root.Find(words); err != nil || len(rest) > 0 {
					return usage("there is no such command to help with; run `%s --help` to list them", a.root.Name())
				}
				show(cmd, words)
				return nil
			}
		}
	}
}

// completes keeps the shell from offering file names where a command takes
// none.
func completes(c *cobra.Command) {
	files := false
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if e, ok := f.Value.(*entry); ok && e.stdin != nil {
			files = true
			return
		}
		if f.Name == "file" {
			return // of api graphql
		}
		if _, set := c.GetFlagCompletionFunc(f.Name); !set {
			_ = c.RegisterFlagCompletionFunc(f.Name, cobra.NoFileCompletions)
		}
	})
	takesWords := strings.Contains(c.Use, " ")
	if c.ValidArgsFunction == nil && (!files || !takesWords) {
		c.ValidArgsFunction = cobra.NoFileCompletions
	}
}
