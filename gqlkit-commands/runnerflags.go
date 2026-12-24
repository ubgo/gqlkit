package commands

import (
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The runner's own flags. The runner reads them itself; those of a command's
// arguments are in flag.go.

// ownFlag is one of them on one command. One that a command does not have is
// never given. It may be typed once: a second value would silently win.
type ownFlag struct {
	name   string
	text   string
	given  bool
	toggle bool
	// wrong is why the flag cannot be meant; said once the command runs.
	wrong string
}

func (f *ownFlag) String() string { return f.text }
func (f *ownFlag) Type() string {
	if f.toggle {
		return "bool"
	}
	return "string"
}

func (f *ownFlag) Set(text string) error {
	if f.toggle {
		on, err := readBool(text)
		if err != nil {
			f.wrong = err.Error()
			return nil
		}
		text = strconv.FormatBool(on)
	}
	if f.given && (!f.toggle || f.text != text) {
		f.wrong = "is given twice"
	}
	f.text, f.given = text, true
	return nil
}

func (f *ownFlag) on() bool { return f.text == "true" }

// runnerFlags are the runner's flags of one command.
type runnerFlags struct {
	output, format, json, jq, sel, showSecrets, noHeaders, dryRun, yes ownFlag

	out *Output
	// names are the flags App.Rename changed.
	names map[string]string
}

func (a *App) flagsOf(cmd *cobra.Command) *runnerFlags {
	f, ok := a.flags[cmd]
	if !ok {
		f = &runnerFlags{names: map[string]string{}}
		a.flags[cmd] = f
	}
	return f
}

// Rename gives one of the runner's flags another name on cmd, "cli-output,o"
// with a short form, because an argument of the API has its own. It is called
// before the flag is added.
func (a *App) Rename(cmd *cobra.Command, flag, name string) { a.flagsOf(cmd).names[flag] = name }

// nameOn is a runner flag's name and short form on cmd; "" when the app turned
// it off.
func (a *App) nameOn(cmd *cobra.Command, key string) (name, short string) {
	if renamed, ok := a.flagsOf(cmd).names[key]; ok {
		name, short, _ = strings.Cut(renamed, ",")
		return name, short
	}
	name = key
	switch key {
	case FlagOutput:
		short = "o"
	case FlagYes:
		short = "y"
	}
	set, ok := a.set.Flags[key]
	switch {
	case !ok:
		return name, short
	case set.Off:
		return "", ""
	case set.Name != "":
		name = set.Name
	}
	if set.Short != "" {
		short = set.Short
	}
	return name, short
}

var ownDocs = map[string]string{
	FlagOutput:      "output format: ",
	FlagJSON:        "compact JSON",
	FlagJQ:          "jq expression over the answer",
	FlagSelect:      "GraphQL selection that replaces the default",
	FlagShowSecrets: "print secret fields unmasked",
	FlagNoHeaders:   "tables without a header row",
	FlagDryRun:      "print the request and send nothing",
	FlagYes:         "answer yes to confirmations",
}

// add registers a runner flag on cmd.
func (a *App) add(cmd *cobra.Command, f *ownFlag, key, more string) {
	name, short := a.nameOn(cmd, key)
	if name == "" {
		return
	}
	f.name = name
	switch key {
	case FlagOutput, FlagJQ, FlagSelect:
	default:
		f.toggle = true
	}
	doc := ownDocs[key]
	if key == FlagJSON {
		switch long, letter := a.nameOn(cmd, FlagOutput); {
		case letter != "":
			doc += " (-" + letter + " json on one line)"
		case long != "":
			doc += " (--" + long + " json on one line)"
		}
	}
	addOwn(cmd, f, name, short, doc+more)
}

func addOwn(cmd *cobra.Command, f *ownFlag, name, short, doc string) {
	flag := cmd.Flags().VarPF(f, name, short, doc)
	if f.toggle {
		flag.NoOptDefVal = "true"
	}
}

// Asks gives cmd the flag --yes, which answers Ctx.Confirm.
func (a *App) Asks(cmd *cobra.Command) { a.add(cmd, &a.flagsOf(cmd).yes, FlagYes, "") }

// DryRun gives a command written in Go the flag --dry-run. Output gives it to
// a generated one.
func (a *App) DryRun(cmd *cobra.Command) { a.add(cmd, &a.flagsOf(cmd).dryRun, FlagDryRun, "") }

// everywhere gives --yes to every command that lacks it, when the app wants a
// script to be able to always pass it. One with a flag of that name keeps its
// own.
func (a *App) everywhere() {
	if !a.set.Flags[FlagYes].Everywhere {
		return
	}
	each(a.root, func(c *cobra.Command) {
		name, short := a.nameOn(c, FlagYes)
		c.InheritedFlags() // merges the parents' into c.Flags()
		if name == "" || a.flagsOf(c).yes.name != "" || c.Flags().Lookup(name) != nil || c.PersistentFlags().Lookup(name) != nil {
			return
		}
		has := func(set *pflag.FlagSet) bool { return set.ShorthandLookup(short) != nil }
		if short != "" && (has(c.Flags()) || has(c.PersistentFlags())) {
			a.flagsOf(c).names[FlagYes] = name
		}
		a.Asks(c)
	})
}

// check refuses what the runner's flags cannot mean, before anything is sent.
func (f *runnerFlags) check(a *App) error {
	for _, x := range []*ownFlag{&f.output, &f.format, &f.json, &f.jq, &f.sel, &f.showSecrets, &f.noHeaders, &f.dryRun, &f.yes} {
		if x.wrong != "" {
			return usage("--%s %s", x.name, x.wrong)
		}
	}
	for _, x := range []*ownFlag{&f.output, &f.format, &f.jq, &f.sel} {
		if err := x.empty(); err != nil {
			return err
		}
	}
	if f.out == nil {
		return nil
	}
	if _, err := f.out.format(a, f); err != nil {
		return err
	}
	if f.jq.given {
		if err := jqx.Check(f.jq.text); err != nil {
			return usage("--%s: %v", f.jq.name, err)
		}
	}
	if !f.sel.given {
		return nil
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: "{ " + f.sel.text + " }"})
	if err != nil || len(doc.Operations) != 1 || len(doc.Fragments) > 0 {
		return usage("--%s is no GraphQL selection: give fields without outer braces, like 'id name'", f.sel.name)
	}
	return nil
}

// empty refuses a flag given as "": a script's variable that was not set.
func (f *ownFlag) empty() error {
	if f.given && strings.TrimSpace(f.text) == "" {
		return usage("--%s is empty", f.name)
	}
	return nil
}

func without(flags []string, key string) bool { return slices.Contains(flags, key) }
