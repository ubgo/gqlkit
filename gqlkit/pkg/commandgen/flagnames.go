package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// stdinSuffix ends the flag of a secret argument.
const stdinSuffix = "-stdin"

// typedFlag is a flag of an argument as a person types it, "" for none.
func typedFlag(a *commandspec.Arg) string {
	if a.Secret && a.Flag != "" {
		return a.Flag + stdinSuffix
	}
	return a.Flag
}

// flagOwner is who has a flag of a command.
type flagOwner struct {
	what   string // "argument id", "the runner's --output"
	chosen bool   // a hook named it
	runner string // the runner flag's key
}

// flagTable is every flag of a command by its name and by its letter.
type flagTable struct {
	names, shorts map[string]flagOwner
	errs          []error
}

func (t *flagTable) take(in map[string]flagOwner, dash, name string, who flagOwner) {
	if name == "" {
		return
	}
	if was, taken := in[name]; taken {
		t.errs = append(t.errs, fmt.Errorf("%s%s is given by both %s and %s; give one another name in a hook", dash, name, was.what, who.what))
		return
	}
	in[name] = who
}

// nameFlags settles the flags of a command: each name and letter is given
// once. A clash with a name a hook chose fails. One the schema makes does
// not: an argument keeps its name and the runner's flag gives way.
func (g *generator) nameFlags(c *commandspec.Command) error {
	t := &flagTable{names: map[string]flagOwner{}, shorts: map[string]flagOwner{}}
	help := flagOwner{what: "cobra's help"}
	t.names[commandspec.FlagHelp], t.shorts["h"] = help, help
	bad := func(format string, args ...any) { t.errs = append(t.errs, fmt.Errorf(format, args...)) }
	named := func(who flagOwner, name, short string) {
		if name != "" && !commandspec.FlagPattern.MatchString(name) {
			bad("%s: %q is not a flag name: letters, digits, '-', '_' and '.', without the leading dashes", who.what, name)
		}
		if short != "" && !commandspec.ShortPattern.MatchString(short) {
			bad("%s: Short %q must be one ASCII letter or digit", who.what, short)
		}
		t.take(t.names, "--", name, who)
		t.take(t.shorts, "-", short, who)
	}
	runner := g.runnerFlags(c)
	var generated []*commandspec.Arg
	for _, a := range c.Args {
		for _, m := range []string{mappedFlag(a)} {
			if m != "" {
				a.Flag = m
			}
		}
		switch {
		case g.isRunnerLimit(c, a), a.Flag == "" && a.Short == "":
		case a.Flag != g.flags[a] || a.Short != "":
			named(flagOwner{what: "argument " + a.Name, chosen: true}, typedFlag(a), a.Short)
		default:
			generated = append(generated, a)
		}
	}
	if c.Custom != nil {
		for _, name := range sortedKeys(c.Custom.Flags) {
			if f := c.Custom.Flags[name]; f != nil {
				named(flagOwner{what: "Custom.Flags", chosen: true}, name, f.Short)
			}
		}
	}
	if o := c.Output; o != nil && o.FormatFlag != "" {
		named(flagOwner{what: "Output.FormatFlag", chosen: true}, o.FormatFlag, o.FormatShort)
	}
	// The runner's flags stand before the generated names, so that a hook's
	// clash with one is told, and give way to those.
	for _, f := range runner {
		named(flagOwner{what: "the runner's " + f.key + " flag (Config.Flags renames it, NoFlags leaves it out)", runner: f.key}, f.name, f.short)
	}
	for _, a := range generated {
		g.nameGenerated(c, t, a)
	}
	g.renamed[c] = map[string]string{}
	for _, f := range runner {
		if t.names[f.name].runner == f.key {
			continue
		}
		name := freeName(t, commandspec.ClashPrefix+f.name)
		t.names[name] = flagOwner{runner: f.key}
		g.renamed[c][f.key] = name
		g.note(c, "--%s is the API's %s; the runner's flag is --%s here", f.name, t.names[f.name].what, name)
	}
	return errors.Join(t.errs...)
}

// mappedFlag is the flag a Bool or Invert setting names.
func mappedFlag(a *commandspec.Arg) string {
	switch {
	case a.Bool != nil:
		return a.Bool.Flag
	case a.Invert != nil:
		return a.Invert.Flag
	}
	return ""
}

// nameGenerated takes the name the generator gave an argument, another one
// where a flag has it that does not give way.
func (g *generator) nameGenerated(c *commandspec.Command, t *flagTable, a *commandspec.Arg) {
	who := flagOwner{what: "argument " + a.Name}
	name := typedFlag(a)
	if !commandWord.MatchString(name) {
		t.errs = append(t.errs, fmt.Errorf("argument %s: Config.Naming.Flag gives %q, which is no flag name: letters, digits, '-', '_' and '.', without the leading dashes", a.Name, a.Flag))
		return
	}
	was, taken := t.names[name]
	switch {
	case !taken || was.runner != "":
	case was.chosen:
		t.take(t.names, "--", name, who)
		return
	default:
		a.Flag = strings.TrimSuffix(freeName(t, "arg-"+name), stdinSuffix)
		g.note(c, "--%s is %s, so argument %s is --%s", name, was.what, a.Name, typedFlag(a))
	}
	t.names[typedFlag(a)] = who
}

// freeName is a name no flag has: name itself, or with a number.
func freeName(t *flagTable, name string) string {
	free := name
	for i := 2; ; i++ {
		if _, taken := t.names[free]; !taken {
			return free
		}
		base, stdin := strings.CutSuffix(name, stdinSuffix)
		if free = fmt.Sprintf("%s-%d", base, i); stdin {
			free += stdinSuffix
		}
	}
}

// runnerFlag is a flag the library adds to a command.
type runnerFlag struct{ key, name, short string }

// runnerFlags are the library's flags on a command, in the order help and
// llms.txt list them, as Config.Flags names them.
func (g *generator) runnerFlags(c *commandspec.Command) []runnerFlag {
	shows := !added(c) || c.Output != nil
	has := map[string]bool{
		commandspec.FlagOutput:      shows,
		commandspec.FlagJSON:        shows,
		commandspec.FlagJQ:          shows,
		commandspec.FlagSelect:      g.takesSelect(c),
		commandspec.FlagAll:         c.Paging != nil,
		commandspec.FlagLimit:       c.Paging != nil,
		commandspec.FlagYes:         asks(c) || g.cfg.Flags[commandspec.FlagYes].Everywhere,
		commandspec.FlagForce:       risky(c),
		commandspec.FlagDryRun:      !added(c) || c.Custom.DryRun,
		commandspec.FlagShowSecrets: g.masks(c),
		commandspec.FlagNoHeaders:   shows && g.hasHeaders(c),
	}
	var out []runnerFlag
	for _, key := range commandspec.GlobalFlagValues {
		name, short, on := commandspec.FlagFor(g.cfg.Flags, key)
		if on && has[key] && !slices.Contains(c.NoFlags, key) {
			out = append(out, runnerFlag{key, name, short})
		}
	}
	return out
}

// runnerName is a runner flag's name on a command, "" when it has none.
func (g *generator) runnerName(c *commandspec.Command, key string) string {
	if name := g.renamed[c][key]; name != "" {
		return name
	}
	for _, f := range g.runnerFlags(c) {
		if f.key == key {
			return f.name
		}
	}
	return ""
}

// isRunnerLimit is whether an argument is a paged command's page size whose
// flag would be the runner's --limit: there is one, the runner's.
func (g *generator) isRunnerLimit(c *commandspec.Command, a *commandspec.Arg) bool {
	name, _, on := commandspec.FlagFor(g.cfg.Flags, commandspec.FlagLimit)
	return on && c.Paging != nil && a.Name == c.Paging.Limit && a.Flag == name
}

// asker is the setting by which a command asks.
func asker(c *commandspec.Command) string {
	switch {
	case c.Confirm != nil:
		return "Confirm"
	case c.Custom.Asks:
		return "Custom.Asks"
	}
	return "Custom.Risky"
}

// risky is whether a command needs --force beside --yes, and riskyBy the setting
// that says so.
func risky(c *commandspec.Command) bool { return riskyBy(c) != "" }

func riskyBy(c *commandspec.Command) string {
	switch {
	case c.Confirm != nil && c.Confirm.Risky:
		return "Confirm.Risky"
	case added(c) && c.Custom.Risky:
		return "Custom.Risky"
	}
	return ""
}

// asks is whether a command may ask before it runs.
func asks(c *commandspec.Command) bool {
	return c.Confirm != nil || added(c) && (c.Custom.Asks || c.Custom.Risky)
}
