package commandgen

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// checkFlags makes every flag name of a command unique:
//   - a name a hook set (Arg.Flag changed after generation, or on an
//     argument a hook added) is never renamed: when it clashes with any
//     other flag of the command (an argument's, a secret's -stdin, a
//     value's, cobra's --help), generation fails naming both;
//   - --help is cobra's: an argument whose generated flag would be --help
//     is named --arg-help;
//   - a translation flag's name (--limit, --output, --all...) stays the
//     API argument's, sent as given: the runner then adds no flag of that
//     name to the command (it uses the clash prefix, --cli-output, where
//     it still needs one), and a note names the command and the flag; the
//     names and the prefix are the app's (Config.Flags, ClashPrefix);
//   - two generated flags with one name (user_id and userId both give
//     --user-id, or an argument and a value's flag): the later one is
//     named after the argument's own name (--user_id), else numbered,
//     with a note.
//
// The flag a positional argument keeps beside its word gives way to any of
// these first (yieldFlags).
func (g *generator) checkFlags(cmd *commandspec.Command) error {
	for _, a := range cmd.Args {
		a.FlagYields = a.Positional > 0 && a.Flag != "" && a.Short == "" && a.Source == nil && !g.byHook(a)
	}
	g.yieldFlags(cmd)
	seen, err := g.hookFlags(cmd)
	if err != nil {
		return err
	}
	note := func(text string) { g.pending = append(g.pending, pendingNote{field: cmd.Field, text: text}) }
	free := func(a *commandspec.Arg, flag string) bool {
		if flag == "" || seen[flag] {
			return false
		}
		return !a.Secret || !seen[flag+"-stdin"]
	}
	for _, a := range cmd.Args {
		if a.Flag == "" {
			continue
		}
		want := a.Flag
		if !g.byHook(a) && !free(a, want) {
			candidates := []string{strings.ReplaceAll(a.Name, ".", "-"), "arg-" + want}
			for i := 2; i < len(cmd.Args)+3; i++ {
				candidates = append(candidates, fmt.Sprintf("%s-%d", want, i))
			}
			for _, c := range candidates {
				if free(a, c) {
					a.Flag = c
					break
				}
			}
			why := "another flag of the command"
			if want == commandspec.FlagHelp {
				why = "cobra's --help"
			}
			note(fmt.Sprintf("--%s (argument %s) clashes with %s; named --%s (set its Flag in a hook to choose)", want, a.Name, why, a.Flag))
		}
		seen[a.Flag] = true
		if a.Secret {
			seen[a.Flag+"-stdin"] = true
		}
	}
	return nil
}

// yieldFlags takes away the flags beside a word whose name something else
// has (commandspec.YieldFlags). It runs before the names are made unique,
// so a clash costs no other flag its name, and again once the secret
// fields are known, which give a command --show-secrets.
func (g *generator) yieldFlags(cmd *commandspec.Command) {
	g.yielded[cmd] = append(g.yielded[cmd], commandspec.YieldFlags(g.mountInput(cmd), nil)...)
}

// noteFlags notes the arguments whose flag yielded, and each name and short
// form of the runner's that a flag of the command has: what MountFlags found,
// so no kind of flag is left out. A value is on many commands: noteValueFlags
// notes it once.
func (g *generator) noteFlags(cmd *commandspec.Command) {
	for _, y := range g.yielded[cmd] {
		g.notes = append(g.notes, fmt.Sprintf("command %s: --%s is %s, so the word %s alone gives the argument %s (set its Flag in a hook to add another)", cmd.Name, y.Flag, y.By, commandspec.EnvName(y.Arg.Name), y.Arg.Name))
	}
	note := func(format string, args ...any) {
		g.notes = append(g.notes, "command "+cmd.Name+": "+fmt.Sprintf(format, args...))
	}
	for _, f := range commandspec.MountFlags(g.mountInput(cmd)).Flags {
		beside := fmt.Sprintf("the runner adds no --%s here (where it needs one, it is --%s%s)", f.AppName, g.clashPrefix(), f.AppName)
		if arg, ok := strings.CutPrefix(f.NameOwner, "argument "); ok {
			note("--%s is the API's argument %s, sent as given; %s", f.AppName, arg, beside)
		} else if f.NameOwner != "" && !strings.HasPrefix(f.NameOwner, valueOwner) {
			note("--%s is its own flag (%s); %s", f.AppName, f.NameOwner, beside)
		}
		if f.Mounted && f.ShortOwner != "" && !strings.HasPrefix(f.ShortOwner, valueOwner) {
			note("-%s is the short form of its own flag (%s), so --%s has none here (set another in a hook to keep it)", f.AppShort, f.ShortOwner, f.Name)
		}
	}
}

// valueOwner starts the owner of a value's flag (MountedFlag.NameOwner).
const valueOwner = "value "

// noteValueFlags notes each value whose flag or short form is one of the
// runner's, once, with the commands that take it.
func (g *generator) noteValueFlags() {
	on := map[string][]string{} // the commands, by the note's two parts
	for _, c := range g.list.Commands {
		for _, f := range commandspec.MountFlags(g.mountInput(c)).Flags {
			if strings.HasPrefix(f.NameOwner, valueOwner) {
				key := fmt.Sprintf("%s: --%s is its flag on %%s; the runner adds no --%s there (where it needs one, it is --%s%s)", f.NameOwner, f.AppName, f.AppName, g.clashPrefix(), f.AppName)
				on[key] = append(on[key], c.Name)
			}
			if f.Mounted && strings.HasPrefix(f.ShortOwner, valueOwner) {
				key := fmt.Sprintf("%s: -%s is its short form on %%s, where --%s has none (give the value another Short to keep it)", f.ShortOwner, f.AppShort, f.Name)
				on[key] = append(on[key], c.Name)
			}
		}
	}
	for text, names := range on {
		g.notes = append(g.notes, fmt.Sprintf(text, commandNames(names)))
	}
}

// commandNames names a few commands and counts the rest.
func commandNames(names []string) string {
	const most = 5
	slices.Sort(names)
	if more := len(names) - most; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:most], ", "), more)
	}
	return strings.Join(names, ", ")
}

// mountInput is a command as the app will mount it.
func (g *generator) mountInput(cmd *commandspec.Command) commandspec.MountInput {
	return commandspec.MountInput{List: g.list, Command: cmd, Flags: g.cfg.Flags, ClashPrefix: g.cfg.ClashPrefix}
}

// byHook reports whether a hook named the argument's flag: it changed
// the name the generator gave, or added the argument.
func (g *generator) byHook(a *commandspec.Arg) bool {
	gen, ok := g.flags[a]
	return a.Flag != "" && (!ok || gen != a.Flag)
}

// hookFlags drops the flag of an argument a lookup fills from a value of
// the same name, and fails when a flag a hook named clashes with another
// flag of the command, naming both. It returns the names taken so far:
// cobra's --help, the values' flags and the hook-named flags.
func (g *generator) hookFlags(cmd *commandspec.Command) (map[string]bool, error) {
	seen := map[string]bool{commandspec.FlagHelp: true}
	owners := map[string][]string{commandspec.FlagHelp: {"cobra's --help"}}
	ofValue := map[string]bool{}
	for _, v := range cmd.Values {
		if val := g.list.Values[v]; val != nil && val.Flag != nil && *val.Flag != "" {
			seen[*val.Flag], ofValue[*val.Flag] = true, true
			owners[*val.Flag] = append(owners[*val.Flag], "value "+v)
		}
	}
	for _, a := range cmd.Args {
		if a.Flag != "" && a.HiddenFlag && a.Source != nil && ofValue[a.Flag] {
			// The value a lookup starts from has the name: the flag that
			// would override the lookup's answer is dropped. A short form a
			// hook gave it stays, and is refused with no flag.
			a.Flag, a.HiddenFlag = "", false
		}
	}
	hooked := map[string]bool{}
	for _, a := range cmd.Args {
		if a.Flag == "" {
			continue
		}
		owners[a.Flag] = append(owners[a.Flag], "argument "+a.Name)
		if a.Secret {
			owners[a.Flag+"-stdin"] = append(owners[a.Flag+"-stdin"], "argument "+a.Name+" (--"+a.Flag+"-stdin)")
		}
		if g.byHook(a) {
			hooked[a.Flag] = true
			if a.Secret {
				hooked[a.Flag+"-stdin"] = true
			}
		}
	}
	var errs []string
	for _, n := range slices.Sorted(maps.Keys(hooked)) {
		seen[n] = true
		if len(owners[n]) > 1 {
			errs = append(errs, fmt.Sprintf("command %s: --%s is given by both %s; a flag name a hook sets is never renamed: give one another Flag in a hook", cmd.Name, n, strings.Join(owners[n], " and ")))
		}
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "\n"))
	}
	return seen, nil
}

// clashPrefix is Config.ClashPrefix or its default.
func (g *generator) clashPrefix() string {
	if g.cfg.ClashPrefix != "" {
		return g.cfg.ClashPrefix
	}
	return commandspec.ClashPrefix
}
