package commandspec

import (
	"maps"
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

// ownFlag is one flag a command mounts itself, and the setting it is from.
type ownFlag struct{ from, name, short string }

// ownFlags are the flags a command mounts before the translation flags, in
// the runner's order: its values' flags, its arguments' (a secret's -stdin
// form included), its format flag and its custom flags.
func ownFlags(l *List, c *Command) []ownFlag {
	var out []ownFlag
	for _, v := range c.Values {
		if val := l.Values[v]; val != nil && OrDefault(val.Flag, "") != "" {
			out = append(out, ownFlag{"value " + v, *val.Flag, val.Short})
		}
	}
	if c.Custom == nil || c.Custom.Mode != ModeAdd {
		for _, a := range c.Args {
			switch {
			case a.Positional > 0 || a.Flag == "":
			case a.Secret:
				out = append(out, ownFlag{"argument " + a.Name, a.Flag, ""}, ownFlag{"argument " + a.Name, a.Flag + "-stdin", a.Short})
			default:
				out = append(out, ownFlag{"argument " + a.Name, a.Flag, a.Short})
			}
		}
		if c.Output != nil && c.Output.FormatFlag != "" {
			out = append(out, ownFlag{"Output.FormatFlag", c.Output.FormatFlag, c.Output.FormatShort})
		}
	}
	if c.Custom != nil {
		for _, name := range slices.Sorted(maps.Keys(c.Custom.Flags)) {
			out = append(out, ownFlag{"Custom.Flags." + name, name, c.Custom.Flags[name].Short})
		}
	}
	return out
}

// OwnFlags are the names of the flags a command mounts itself. A
// translation flag whose name is taken here gets the clash prefix on this
// command.
func OwnFlags(l *List, c *Command) map[string]bool {
	own := map[string]bool{}
	for _, f := range ownFlags(l, c) {
		own[f.name] = true
	}
	return own
}
