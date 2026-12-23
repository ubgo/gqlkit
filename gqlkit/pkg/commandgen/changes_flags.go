package commandgen

import (
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagSettings are the app's flag settings as the list keeps them for the
// next generation.
func flagSettings(cfg Config) *commandspec.FlagSettings {
	return &commandspec.FlagSettings{Flags: maps.Clone(cfg.Flags), ClashPrefix: cfg.ClashPrefix}
}

// flagSettingChanges reports what other flag settings (Config.Flags,
// Config.ClashPrefix) do to the commands of the old list that are still
// there: each old command is mounted with the old settings and the new, and
// what differs is told once for the app where it is the setting's plain
// effect ("the runner's --yes is now --force"), else for the command (a
// clash name, a short form another flag has now). What changed of the
// commands themselves is told by commandChanges, under the new settings. An
// older list does not hold its settings: nothing is said.
func flagSettingChanges(old, cur *commandspec.List, now commandspec.MountInput, on func(cmd string, tell func(set *changeSet))) {
	if old.AppFlags == nil {
		return
	}
	was := commandspec.MountInput{Flags: old.AppFlags.Flags, ClashPrefix: old.AppFlags.ClashPrefix}
	commands := runsAt(cur)
	kept := slices.DeleteFunc(slices.Clone(old.Commands), func(c *commandspec.Command) bool { return commands[c.Name] == nil })
	if commandspec.IsTrue(old.Agents.RawAPI) && commandspec.IsTrue(cur.Agents.RawAPI) {
		kept = append(kept, commandspec.APIGraphQL())
	}
	before, after := appFlags(was.Flags), appFlags(now.Flags)
	plain := settingLines(before, after)
	told := map[SummaryChange]bool{}
	app := func(kind string, breaks bool, text string) {
		line := SummaryChange{Kind: kind, Text: text, Breaks: breaks}
		if told[line] {
			return
		}
		told[line] = true
		on("", func(set *changeSet) {
			if breaks {
				set.breaks(kind, "%s", text)
			} else {
				set.keeps(kind, "%s", text)
			}
		})
	}
	// Every command had the flag, or has it now: one line, whatever the
	// list's commands take, as the app's own commands take it too.
	everywhere := map[string]bool{}
	for _, key := range commandspec.EverywhereFlags {
		_, had := before[key]
		flag, has := after[key]
		all := commandspec.Everywhere(now.Flags, key)
		if !had || !has || all == commandspec.Everywhere(was.Flags, key) {
			continue
		}
		everywhere[key] = true
		if all {
			app(ChangeFlagAdded, false, "the runner's --"+flag.name+" is taken by every command")
		} else {
			app(ChangeFlagRemoved, true, "the runner's --"+flag.name+" is no longer taken by every command, only where it does something")
		}
	}
	for _, c := range kept {
		for _, line := range settingLines(runnerSurface(old, c, was), runnerSurface(old, c, now)) {
			switch {
			case everywhere[line.key] && !line.both:
			case slices.Contains(plain, line):
				app(line.kind, line.breaks, "the runner's "+line.text)
			default:
				on(nameNow(commands, c), func(set *changeSet) {
					if line.breaks {
						set.breaks(line.kind, "%s", line.text)
					} else {
						set.keeps(line.kind, "%s", line.text)
					}
				})
			}
		}
	}
}

// nameNow is the name a command of the old list has now; api graphql is
// not in the list.
func nameNow(commands map[string]*commandspec.Command, c *commandspec.Command) string {
	if to := commands[c.Name]; to != nil {
		return to.Name
	}
	return c.Name
}

// settingLine is one difference two flag settings make: the flag's key,
// whether both settings give it, and the change.
type settingLine struct {
	key    string
	both   bool
	kind   string
	breaks bool
	text   string
}

// runnerFlag is a runner flag as one command, or the app, has it.
type runnerFlag struct{ name, short string }

// appFlags are the runner's flags as the settings alone name them.
func appFlags(set map[string]commandspec.FlagSetting) map[string]runnerFlag {
	out := map[string]runnerFlag{}
	for _, key := range commandspec.GlobalFlagValues {
		if name, short, on := commandspec.FlagFor(set, key); on {
			out[key] = runnerFlag{name, short}
		}
	}
	return out
}

// runnerSurface are the runner's flags a command takes under the settings.
func runnerSurface(l *commandspec.List, c *commandspec.Command, mount commandspec.MountInput) map[string]runnerFlag {
	mount.List, mount.Command = l, c
	out := map[string]runnerFlag{}
	for _, f := range commandspec.MountFlags(mount).Mounted() {
		out[f.Key] = runnerFlag{f.Name, f.Short}
	}
	return out
}

// settingLines are the differences of two sets of runner flags.
func settingLines(was, now map[string]runnerFlag) []settingLine {
	var out []settingLine
	for _, key := range commandspec.GlobalFlagValues {
		w, had := was[key]
		n, has := now[key]
		line := settingLine{key: key, both: had && has, kind: ChangeFlagRemoved, breaks: true}
		add := func(text string) { line.text = text; out = append(out, line) }
		switch {
		case !had && !has:
		case !has:
			add("--" + w.name + " removed")
		case !had:
			line.kind, line.breaks = ChangeFlagAdded, false
			add("--" + n.name + " added")
		default:
			if w.name != n.name {
				add("--" + w.name + " is now --" + n.name)
			}
			switch {
			case w.short == "" || w.short == n.short:
			case n.short == "":
				add("-" + w.short + " (--" + w.name + ") removed")
			default:
				add("-" + w.short + " (--" + w.name + ") is now -" + n.short)
			}
		}
	}
	return out
}
