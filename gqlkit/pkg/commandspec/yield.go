package commandspec

import "slices"

// Yielded is an argument YieldFlags took the flag of, the name it had, and
// what has that name.
type Yielded struct {
	Arg      *Arg
	Flag, By string
}

// YieldFlags takes away each flag of a command that is only the second way
// to give a positional argument (Arg.FlagYields) and whose name something
// else has: a value, another argument, the format flag or a custom flag of
// the command, one of the app's flags (appHas; nil: none are known) or a
// flag of the runner's that the command takes under the settings of in. The
// word still gives the argument, so a command line that worked before the
// argument had a flag works, and means the same. The generator calls it
// with what it knows, and Mount with the app's flags.
func YieldFlags(in MountInput, appHas func(name string) bool) []Yielded {
	var out []Yielded
	for _, a := range in.Command.Args {
		if !a.FlagYields || a.Flag == "" || a.Positional == 0 || a.Short != "" {
			continue
		}
		name := a.Flag
		a.Flag = ""
		by := flagOwner(in, name, appHas)
		if by == "" {
			a.Flag = name
			continue
		}
		a.FlagYields = false
		out = append(out, Yielded{a, name, by})
	}
	return out
}

// flagOwner is what has a flag name on a command, "" for nothing.
func flagOwner(in MountInput, name string, appHas func(name string) bool) string {
	own := ownFlags(in.List, in.Command)
	if i := slices.IndexFunc(own, func(f ownFlag) bool { return f.name == name }); i >= 0 {
		return own[i].from
	}
	if appHas != nil && appHas(name) {
		return "a flag of the app"
	}
	if slices.ContainsFunc(MountFlags(in).Mounted(), func(f MountedFlag) bool { return f.Name == name }) {
		return "the runner's flag"
	}
	return ""
}
