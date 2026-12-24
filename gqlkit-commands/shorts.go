package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// shortsGivenEmpty writes -u= as --user=: a script's `-u=$NAME` with NAME not
// set, which pflag reads as the value "=".
func (a *App) shortsGivenEmpty(args []string) []string {
	empty := func(arg string) bool { return len(arg) == 3 && arg[0] == '-' && arg[1] != '-' && arg[2] == '=' }
	if !slices.ContainsFunc(args, empty) {
		return args
	}
	cmd, _, err := a.root.Find(args)
	if err != nil {
		return args
	}
	cmd.InheritedFlags() // merges the parents' into cmd.Flags()
	out := slices.Clone(args)
	for i := 0; i < len(out) && out[i] != "--"; i++ {
		arg := out[i]
		if empty(arg) {
			if f := cmd.Flags().ShorthandLookup(arg[1:2]); f != nil {
				out[i] = "--" + f.Name + "="
			}
		} else if takesNext(cmd, arg) {
			i++ // the value of this one, whatever it looks like
		}
	}
	return out
}

// takesNext is whether an argument is a flag whose value is the next one.
func takesNext(cmd *cobra.Command, arg string) bool {
	name, long := strings.CutPrefix(arg, "--")
	var f *pflag.Flag
	if long {
		f = cmd.Flags().Lookup(name)
	} else if len(arg) == 2 && arg[0] == '-' {
		f = cmd.Flags().ShorthandLookup(arg[1:])
	}
	return f != nil && f.NoOptDefVal == ""
}
