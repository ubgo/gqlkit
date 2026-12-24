package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// ahead moves the runner's flags that stand before a command's words behind
// them: `acme --json widget list` is `acme widget list --json`. cobra would take
// "widget" for the value of a flag the root does not know. A flag no command
// has is an error that names it.
func (a *App) ahead(args []string) ([]string, error) {
	var words, moved []string
	cmd, i := a.root, 0
	for i < len(args) && cmd.HasSubCommands() {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			next := subcommand(cmd, arg)
			if next == nil {
				break
			}
			cmd, words, i = next, append(words, arg), i+1
			continue
		}
		valued, runner, known := a.flagAhead(cmd, arg)
		if !known && !namesCommand(cmd, args[i+1:]) {
			break // cobra says it better
		}
		if !known {
			name, _, _ := strings.Cut(arg, "=")
			return nil, usage("unknown flag: %s", name)
		}
		n := 1
		if valued && i+1 < len(args) {
			n = 2
		}
		if i += n; runner {
			moved = append(moved, args[i-n:i]...)
		} else {
			words = append(words, args[i-n:i]...)
		}
	}
	if len(moved) == 0 {
		return args, nil
	}
	return slices.Concat(words, moved, args[i:]), nil
}

// flagAhead reads a flag that stands before a command's word: whether the next
// argument is its value, whether it is the runner's, which cmd itself lacks,
// and whether anything has it.
func (a *App) flagAhead(cmd *cobra.Command, arg string) (valued, runner, known bool) {
	name, _, given := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	short := !strings.HasPrefix(arg, "--")
	if short && len(name) > 1 {
		name, given = name[:1], true // -ojson
	}
	cmd.InheritedFlags() // merges the parents' into cmd.Flags()
	var f *pflag.Flag
	if short && name != "" {
		f = cmd.Flags().ShorthandLookup(name)
	} else if name != "" {
		f = cmd.Flags().Lookup(name)
	}
	if f != nil || name == "help" || short && name == "h" {
		return f != nil && f.NoOptDefVal == "" && !given, false, true
	}
	for _, key := range runnerKeys {
		long, letter := a.nameOn(cmd, key)
		if long != "" && !short && name == long || letter != "" && short && name == letter {
			return !given && slices.Contains(valuedKeys, key), true, true
		}
	}
	return false, false, false
}

var (
	valuedKeys = []string{FlagOutput, FlagJQ, FlagSelect, FlagLimit}
	runnerKeys = append([]string{FlagJSON, FlagAll, FlagYes, FlagDryRun, FlagShowSecrets, FlagNoHeaders}, valuedKeys...)
)

// subcommand is the command under cmd with a name or another name.
func subcommand(cmd *cobra.Command, word string) *cobra.Command {
	for _, c := range cmd.Commands() {
		if c.Name() == word || c.HasAlias(word) {
			return c
		}
	}
	return nil
}

func namesCommand(cmd *cobra.Command, args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return subcommand(cmd, arg) != nil })
}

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
