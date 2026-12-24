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
	yields := func(a *Arg) bool { return a.FlagYields && a.Flag != "" && a.Positional > 0 && a.Short == "" }
	if !slices.ContainsFunc(in.Command.Args, yields) {
		return nil
	}
	owners := map[string][]string{} // what has each flag name, in order
	for _, f := range ownFlags(in.List, in.Command) {
		owners[f.name] = append(owners[f.name], f.from)
	}
	// The names a flag of the runner's may have here: the app's, and the one
	// with the clash prefix where a flag of the command has that.
	runners := map[string]bool{}
	for _, f := range MountFlags(in).Flags {
		runners[f.AppName], runners[f.Name] = true, true
	}
	var out []Yielded
	for _, a := range in.Command.Args {
		if !yields(a) {
			continue
		}
		name, self := a.Flag, "argument "+a.Name
		notSelf := func(from string) bool { return from != self }
		by := ""
		if i := slices.IndexFunc(owners[name], notSelf); i >= 0 {
			by = owners[name][i]
		} else if appHas != nil && appHas(name) {
			by = "a flag of the app"
		} else if runners[name] {
			// Which it has hangs on the command's flags, so they are read
			// without this one.
			a.Flag = ""
			if slices.ContainsFunc(MountFlags(in).Mounted(), func(f MountedFlag) bool { return f.Name == name }) {
				by = "the runner's flag"
			}
			a.Flag = name
		}
		if by == "" {
			continue
		}
		for _, gone := range []string{name, name + "-stdin"} { // the second is a secret's
			if i := slices.Index(owners[gone], self); i >= 0 {
				owners[gone] = slices.Delete(owners[gone], i, i+1)
			}
		}
		a.Flag, a.FlagYields = "", false
		out = append(out, Yielded{a, name, by})
	}
	return out
}
