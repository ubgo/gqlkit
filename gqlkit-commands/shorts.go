package commands

import "slices"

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
		} else if _, takesNext := lastFlag(cmd.Flags(), arg); takesNext {
			i++ // the value of this one, whatever it looks like
		}
	}
	return out
}
