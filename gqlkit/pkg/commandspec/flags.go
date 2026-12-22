package commandspec

import (
	"slices"
)

// FlagSetting is how an app mounts one translation flag: its name, its
// one-letter short form, or off. The zero value keeps the default.
type FlagSetting struct {
	Name  string
	Short string
	Off   bool
}

// defaultShort are the translation flags' default short forms.
var defaultShort = map[string]string{FlagOutput: "o", FlagYes: "y"}

// FlagFor is the name and short form a translation flag gets with set
// (nil set: the defaults); on is false when it is turned off.
func FlagFor(set map[string]FlagSetting, flag string) (name, short string, on bool) {
	name, short = flag, defaultShort[flag]
	if f, ok := set[flag]; ok {
		if f.Off {
			return "", "", false
		}
		if f.Name != "" {
			name = f.Name
		}
		if f.Short != "" {
			short = f.Short
		}
	}
	return name, short, true
}

// RunnerAdds reports whether the runner adds a translation flag to a
// command: --all and --limit on paged commands, --yes where it confirms,
// --show-secrets where the answer has secret fields or --select can ask for
// one, --select where the answer has fields, --no-headers where a table is
// possible (Tableable); a new custom command gets all but --select, the
// rest everywhere; never one in the command's NoFlags. The runner mounts by it and llms.txt and describe
// list by it, so they cannot disagree.
func RunnerAdds(l *List, c *Command, flag string) bool {
	if slices.Contains(c.NoFlags, flag) {
		return false
	}
	custom := c.Kind == KindCustom
	fields := c.SelectPlaceholder != ""
	switch flag {
	case FlagAll, FlagLimit:
		return c.Paging != nil
	case FlagYes:
		return c.Confirm != nil || custom
	case FlagShowSecrets:
		return len(c.SecretPaths) > 0 || custom || (len(c.SelectSecrets) > 0 && RunnerAdds(l, c, FlagSelect))
	case FlagSelect:
		return c.Field != "" && fields
	case FlagNoHeaders:
		return custom || Tableable(l, c)
	}
	return true
}

// TranslationFlags describes the flags the runner adds to generated
// commands, named as set gives them, as [flag, doc] pairs, each saying
// where it appears; the runner's describe uses the same list. On a command
// whose own API argument takes one of these names, the argument keeps it
// and the runner's flag is --cli-<name> there.
func TranslationFlags(set map[string]FlagSetting) [][2]string {
	docs := map[string]string{
		FlagOutput:      "output format",
		FlagJSON:        "compact JSON (same as -o json)",
		FlagJQ:          "jq expression over the answer",
		FlagSelect:      "GraphQL selection that replaces the default (commands whose answer has fields)",
		FlagAll:         "follow every page (paged commands)",
		FlagLimit:       "stop after N items (paged commands)",
		FlagYes:         "answer yes to confirmations (commands that confirm)",
		FlagDryRun:      "print the request, send nothing",
		FlagShowSecrets: "print secret fields unmasked (commands with secret fields)",
		FlagNoHeaders:   "tables without a header row (commands with tables)",
	}
	var out [][2]string
	for _, f := range GlobalFlagValues {
		name, short, on := FlagFor(set, f)
		if !on {
			continue
		}
		shown := "--" + name
		if short != "" {
			shown = "-" + short + ", " + shown
		}
		out = append(out, [2]string{shown, docs[f]})
	}
	return out
}

// OwnFlags are the long flags a command mounts before the translation
// flags: its arguments' flags (a secret's -stdin form included), its
// values' flags, its custom flags and its format flag. A translation flag
// whose name is taken here gets the clash prefix on this command.
func OwnFlags(l *List, c *Command) map[string]bool {
	own := map[string]bool{}
	add := func(name string) {
		if name != "" {
			own[name] = true
		}
	}
	for _, v := range c.Values {
		if val := l.Values[v]; val != nil {
			add(OrDefault(val.Flag, ""))
		}
	}
	if c.Custom != nil {
		for name := range c.Custom.Flags {
			add(name)
		}
		if c.Custom.Mode == ModeAdd {
			return own
		}
	}
	for _, a := range c.Args {
		if a.Positional > 0 {
			continue
		}
		add(a.Flag)
		if a.Secret && a.Flag != "" {
			add(a.Flag + "-stdin")
		}
	}
	if c.Output != nil {
		add(c.Output.FormatFlag)
	}
	return own
}
