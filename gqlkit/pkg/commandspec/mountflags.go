package commandspec

import (
	"maps"
	"slices"
	"strings"
)

// This file is the one place that decides which translation flags a
// command takes and under which name and short form. The runner mounts
// what MountFlags returns, and describe, llms.txt (generated or printed by
// `describe --llms`) and ListFlagGaps read the same result, so what is
// mounted and what is described cannot disagree. Nothing else reads
// NoFlags, applies the clash prefix, drops a taken short form or decides a
// flag's scope (a guard test scans the packages for that).

// MountInput is what MountFlags needs to know about one command.
type MountInput struct {
	// List is the command list (its secret fields and formats decide some
	// scopes).
	List *List
	// Command is the list command (or APIGraphQL()); nil for a command
	// outside the list: the root, a group, describe, api or one of the
	// app's own, which takes only the flags set Everywhere.
	Command *Command
	// Flags are the app's flag settings (Options.Flags,
	// commandgen.Config.Flags); nil keeps the defaults.
	Flags map[string]FlagSetting
	// ClashPrefix goes before a flag's name where the command's own flag
	// has it; "" is ClashPrefix.
	ClashPrefix string
	// Taken reports whether a command outside the list already has a flag
	// of that name or short form (its own, or one it inherits); such a
	// command keeps its own and gets no runner flag of that name. Nil:
	// nothing is taken. Not read for a list command, whose own flags come
	// from the list.
	Taken func(name, short string) bool
}

// MountedFlag is one translation flag the app has on, as one command has
// it.
type MountedFlag struct {
	// Key is the flag's default name, the key of Options.Flags (FlagYes).
	Key string
	// AppName and AppShort are the name and short form the app's settings
	// give it: how the app's flag list shows it.
	AppName, AppShort string
	// Name and Short are how the command takes it: the clash prefix before
	// AppName where the command's own flag has that name, no short form
	// where its own or an earlier flag has that one. Empty when the
	// command does not take it; Name is the clash name it could not take
	// when Refused.
	Name, Short string
	// Claimed: the flag's scope covers the command (it is a paged command
	// for --all, it confirms for --yes, every command for a flag set
	// Everywhere), so the app's flag list says it takes the flag; NoFlags
	// or a clash may still keep it off or rename it.
	Claimed bool
	// Mounted: the command takes the flag, as Name and Short.
	Mounted bool
	// OwnName: one of the command's own flags has AppName (the API's
	// argument keeps it). Mounted with OwnName means Name has the clash
	// prefix.
	OwnName bool
	// NameOwner and ShortOwner are the command's own flags that have AppName
	// and AppShort, as the list names what they are from ("argument org",
	// "value org"); "" for none. The generator notes both.
	NameOwner, ShortOwner string
	// Refused: the flag fits but its name and its clash name are both the
	// command's own; the runner's Mount fails naming both.
	Refused bool
}

// Show is the flag as the command takes it ("-y, --yes", "--cli-yes"); ""
// when it does not.
func (f MountedFlag) Show() string {
	if !f.Mounted {
		return ""
	}
	return ShowFlag(f.Name, f.Short)
}

// Gap reports whether the command takes the flag otherwise than the app's
// flag list shows it although its scope covers the command, and how
// (FlagGap.Flag: "" when it does not take it at all).
func (f MountedFlag) Gap() (string, bool) {
	if !f.Claimed {
		return "", false
	}
	got := f.Show()
	return got, got != ShowFlag(f.AppName, f.AppShort)
}

// FlagMount is the translation flags of one command, one entry per flag
// the app has on, in the order the runner mounts them (GlobalFlagValues).
type FlagMount struct {
	Flags []MountedFlag
}

// Get is the flag of key the command takes; ok is false when it does not
// take it (off, out of scope, in NoFlags or refused).
func (m FlagMount) Get(key string) (MountedFlag, bool) {
	for _, f := range m.Flags {
		if f.Key == key && f.Mounted {
			return f, true
		}
	}
	return MountedFlag{}, false
}

// Mounted are the flags the command takes, in mount order.
func (m FlagMount) Mounted() []MountedFlag {
	var out []MountedFlag
	for _, f := range m.Flags {
		if f.Mounted {
			out = append(out, f)
		}
	}
	return out
}

// MountFlags is the set of translation flags a command takes, computed
// from the list and the app's settings alone. It is the single source:
// the runner mounts exactly this (and fails Mount where it cannot), and
// describe, llms.txt and ListFlagGaps describe exactly this.
//
// For a list command (and api graphql) each flag the app has on is taken
// where its scope covers the command (flagInScope) and the command's
// NoFlags does not drop it. A name one of the command's own flags has
// gets the clash prefix (Refused when that is taken too); a short form
// its own flags or an earlier translation flag have is dropped. A command
// outside the list takes only the flags set Everywhere, and none whose
// name or short form it already has (Taken).
func MountFlags(in MountInput) FlagMount {
	clashPrefix := in.ClashPrefix
	if clashPrefix == "" {
		clashPrefix = ClashPrefix
	}
	names, shorts := map[string]string{}, map[string]string{} // by what has it
	if in.Command != nil {
		for _, f := range ownFlags(in.List, in.Command) {
			names[f.name] = f.from
			if f.short != "" {
				shorts[f.short] = f.from
			}
		}
	}
	var m FlagMount
	for _, key := range GlobalFlagValues {
		name, short, on := FlagFor(in.Flags, key)
		if !on {
			continue
		}
		f := MountedFlag{Key: key, AppName: name, AppShort: short}
		if in.Command == nil {
			f.Claimed = Everywhere(in.Flags, key)
			f.Mounted = f.Claimed && (in.Taken == nil || !in.Taken(name, short))
			if f.Mounted {
				f.Name, f.Short = name, short
			}
			m.Flags = append(m.Flags, f)
			continue
		}
		f.Claimed = flagInScope(in.List, in.Command, key, in.Flags)
		f.NameOwner, f.ShortOwner = names[name], shorts[short]
		f.OwnName = f.NameOwner != ""
		if !f.Claimed || in.Command.drops(key) {
			m.Flags = append(m.Flags, f)
			continue
		}
		if f.OwnName {
			name = clashPrefix + name
			if names[name] != "" {
				f.Name, f.Refused = name, true
				m.Flags = append(m.Flags, f)
				continue
			}
		}
		if f.ShortOwner != "" {
			short = ""
		}
		names[name] = runnersFlag
		if short != "" {
			shorts[short] = runnersFlag
		}
		f.Name, f.Short, f.Mounted = name, short, true
		m.Flags = append(m.Flags, f)
	}
	return m
}

// runnersFlag is the owner of a flag the runner has put on a command.
const runnersFlag = "the runner's flag"

// ownerWords is an owner of MountedFlag for a person: "the API's argument",
// "value org's flag", "the command's own flag".
func ownerWords(owner string) string {
	switch {
	case strings.HasPrefix(owner, "argument "):
		return "the API's argument"
	case strings.HasPrefix(owner, "value "):
		return owner + "'s flag"
	}
	return "the command's own flag"
}

// drops reports whether a command goes without a translation flag its scope
// covers: one of NoFlags, and --select where a handler replaces the command
// and does not say it takes part (CustomSpec.Select).
func (c *Command) drops(flag string) bool {
	handled := c.Custom != nil && c.Custom.Mode == ModeReplace && !c.Custom.Select
	return slices.Contains(c.NoFlags, flag) || flag == FlagSelect && handled
}

// flagInScope reports whether a translation flag's scope covers a list
// command, before it drops any (drops): --all and --limit on paged commands, --yes
// where it confirms, --confirm where a confirmation asks for a value typed
// back (Match), --show-secrets where the answer has secret fields or
// --select can ask for one, --select where the answer has fields,
// --no-headers where a table is possible (tableable); a new custom command
// gets all but --select, and --show-secrets only when the list declares
// secret fields (HasSecretFields); api graphql (BuiltinAPIGraphQL) as a
// custom command but --yes, as it asks nothing; a flag set Everywhere and
// the rest everywhere.
func flagInScope(l *List, c *Command, flag string, set map[string]FlagSetting) bool {
	if Everywhere(set, flag) {
		return true
	}
	custom := c.Kind == KindCustom
	fields := c.SelectPlaceholder != ""
	switch flag {
	case FlagAll, FlagLimit:
		return c.Paging != nil
	case FlagYes:
		return c.Confirm != nil || custom && c.Name != BuiltinAPIGraphQL
	case FlagConfirm:
		return c.MatchArg() != nil
	case FlagShowSecrets:
		selects := len(c.SelectSecrets) > 0 && flagInScope(l, c, FlagSelect, set) && !c.drops(FlagSelect)
		return len(c.SecretPaths) > 0 || custom && HasSecretFields(l) || selects
	case FlagSelect:
		return c.Field != "" && fields
	case FlagNoHeaders:
		return custom || tableable(l, c)
	}
	return true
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
			case a.Flag == "":
			case a.Secret:
				out = append(out, ownFlag{"argument " + a.Name, a.Flag, ""}, ownFlag{"argument " + a.Name, a.Flag + "-stdin", a.Short})
			default:
				out = append(out, ownFlag{"argument " + a.Name, a.Flag, a.Short})
			}
		}
	}
	if f, ok := CommandFormatFlag(l, c); ok {
		out = append(out, ownFlag{"Output.FormatFlag", f.Name, f.Short})
	}
	if c.Custom != nil {
		for _, name := range slices.Sorted(maps.Keys(c.Custom.Flags)) {
			out = append(out, ownFlag{"Custom.Flags." + name, name, c.Custom.Flags[name].Short})
		}
	}
	return out
}
