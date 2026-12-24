package commandgen

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// listChanges lists what changed from old to cur, command by command (by
// name), each command's changes in changeKinds order. A command found
// under its old name by an alias is compared with what runs there now.
func listChanges(old, cur *commandspec.List, mount commandspec.MountInput) []SummaryChange {
	var out []SummaryChange
	scalars, masks := scalarKinds(old, cur), &maskDiffs{}
	on := func(cmd string, tell func(set *changeSet)) {
		set := &changeSet{command: cmd, scalars: scalars}
		tell(set)
		out = append(out, set.summary()...)
	}
	on("", func(set *changeSet) { appChanges(old, cur, mount, set) })
	flagSettingChanges(old, cur, mount, on)
	was, now := runsAt(old), runsAt(cur)
	inputs := newInputDiffs(old, cur)
	keeps := map[*commandspec.Command]string{} // a command that runs under an old command's name
	for _, prev := range old.Commands {
		c := now[prev.Name]
		if c == nil {
			on(prev.Name, func(set *changeSet) { set.breaks(ChangeCommandRemoved, "removed") })
			continue
		}
		if c.Name != prev.Name {
			keeps[c] = prev.Name
		}
		on(c.Name, func(set *changeSet) {
			commandChanges(inputs, prev, c, mount, masks, set)
			for _, path := range namePaths(prev)[1:] {
				if now[path] == nil {
					set.breaks(ChangeCommandRemoved, "alias %q removed", path)
				} else if now[path] != c {
					set.breaks(ChangeCommandRemoved, "alias %q now runs %q", path, now[path].Name)
				}
			}
		})
	}
	masks.report(old, cur, on)
	for _, c := range cur.Commands {
		on(c.Name, func(set *changeSet) {
			switch prev := was[c.Name]; {
			case prev == nil && keeps[c] != "":
				set.keeps(ChangeCommandAdded, "added; %q still runs it", keeps[c])
			case prev == nil:
				set.keeps(ChangeCommandAdded, "added")
			case prev.Name != c.Name && now[prev.Name] != c:
				set.breaks(ChangeCommandAdded, "added; it was an alias of %q", prev.Name)
			}
		})
	}
	groups := cur.GroupPaths()
	for _, group := range old.GroupPaths() {
		for _, a := range old.Groups[group] {
			if slices.Contains(groups, group) && !slices.Contains(cur.Groups[group], a) {
				on(group, func(set *changeSet) { set.breaks(ChangeCommandRemoved, "alias %q removed", a) })
			}
		}
	}
	slices.SortStableFunc(out, func(a, b SummaryChange) int {
		return cmp.Or(strings.Compare(a.Command, b.Command), slices.Index(changeKinds, a.Kind)-slices.Index(changeKinds, b.Kind), strings.Compare(a.Text, b.Text))
	})
	return out
}

// runsAt is the command each path of a list runs: its name and aliases,
// under its groups' names and aliases.
func runsAt(l *commandspec.List) map[string]*commandspec.Command {
	runs := map[string]*commandspec.Command{}
	for _, c := range l.Commands {
		for _, path := range namePaths(c) {
			for _, p := range groupNames(l, path) {
				if runs[p] == nil {
					runs[p] = c
				}
			}
		}
	}
	return runs
}

// groupNames is a path and the same path through its groups' aliases.
func groupNames(l *commandspec.List, path string) []string {
	group := parentPath(path)
	if group == "" {
		return []string{path}
	}
	var out []string
	for _, above := range groupNames(l, group) {
		out = append(out, above+path[len(group):])
	}
	outer := strings.TrimSpace(parentPath(group) + " ")
	for _, a := range l.Groups[group] {
		if outer != "" {
			a = outer + " " + a
		}
		out = append(out, a+path[len(group):])
	}
	return out
}

// commandChanges lists how one command changed from prev to c.
func commandChanges(inputs *inputDiffs, prev, c *commandspec.Command, mount commandspec.MountInput, masks *maskDiffs, set *changeSet) {
	old, cur := inputs.old, inputs.cur
	was, now := commandSurface(old, prev, mount), commandSurface(cur, c, mount)
	fields := findInputs(inputs, prev, c)
	// The runner's flags that come and go with a page, a question or an
	// answer are named by its line.
	var told []string
	gone := func(when bool, keys ...string) string {
		if !when {
			return ""
		}
		told = append(told, keys...)
		return goneText(was, now, keys...)
	}
	unpaged := gone(was.paging != "" && now.paging == "", commandspec.FlagAll, commandspec.FlagLimit)
	unasked := gone(prev.Confirm != nil && (c.Confirm == nil || confirmFlag(prev) != confirmFlag(c)), commandspec.FlagYes, commandspec.FlagConfirm)
	unread := gone(prev.SelectPlaceholder != "" && c.SelectPlaceholder == "" && prev.Returns != "" && c.Returns != "", commandspec.FlagSelect, commandspec.FlagNoHeaders, commandspec.FlagShowSecrets)
	gone(noneSecretNow(old, cur), commandspec.FlagShowSecrets) // the app's line tells
	surfaceChanges(was, now, fields.field, told, set)
	fields.report(set)
	confirmChanges(prev, c, unasked, func(c *commandspec.Command) string { return confirmNeeds(cur, c, mount) }, set)
	answerChanged(old, cur, prev, c, unread, masks, set)
	sentChanges(prev, c, set)
	formatChanges(old, cur, prev, c, set)
	switch {
	case was.paging == "" && now.paging != "":
		all := now.runner[commandspec.FlagAll]
		if all == "" { // off, or in NoFlags
			set.breaks(ChangePaged, "now paged (%s); a run sends one request", now.paging)
			break
		}
		set.breaks(ChangePaged, "now paged (%s); without %s a run sends one request, %s follows every page", now.paging, all, all)
	case was.paging != "" && now.paging == "":
		set.breaks(ChangeUnpaged, "no longer paged; a run sends one request%s", unpaged)
	case prev.Paging != nil && c.Paging != nil && prev.Paging.Items != c.Paging.Items:
		set.breaks(ChangePaged, "the items of a page are read at `%s`, was `%s`", c.Paging.Items, prev.Paging.Items)
	}
}

// sentChanges reports what a run sends or passes on otherwise, though
// every word and flag is as it was: another field of the API, an argument
// the app fills from elsewhere, a flag that gives another argument.
func sentChanges(prev, c *commandspec.Command, set *changeSet) {
	if prev.Field != "" && c.Field != "" && prev.Field != c.Field {
		set.breaks(ChangeAnswer, "calls %s, was %s", c.Field, prev.Field)
	}
	if prev.Custom != nil && c.Custom != nil && prev.Custom.Passthrough && !c.Custom.Passthrough {
		set.breaks(ChangePositional, "no longer passes on the words after --")
	}
	for _, a := range c.Args {
		was := argOf(prev, a)
		if was != nil && was.Source != nil && a.Source != nil && *was.Source != *a.Source {
			set.breaks(ChangeDefault, "%s comes from %s, was %s", a.Name, filledFrom(a.Source), filledFrom(was.Source))
		}
		for _, b := range prev.Args {
			if a.Flag == "" || b.Flag != a.Flag || b.Name == a.Name || b.Secret != a.Secret {
				continue
			}
			// A new name in the schema is no change; the argument the flag
			// gave, still there, is.
			if argOf(c, b) != nil {
				set.breaks(ChangeValues, "--%s gives %s, was %s", a.Flag, a.Name, b.Name)
			}
		}
	}
}

func filledFrom(s *commandspec.ArgSource) string {
	if s.Resolve != "" {
		return "the lookup " + s.Resolve
	}
	return "the value " + s.Value
}

// argOf is the argument of prev that a is now: the same name, a whole
// object with a whole object.
func argOf(prev *commandspec.Command, a *commandspec.Arg) *commandspec.Arg {
	if a.Kind == commandspec.ArgObject {
		return prev.Whole(a.Name)
	}
	return prev.Arg(a.Name)
}

// confirmChanges reports a question a run asks now, asks no longer, or
// asks on another condition or with another value typed back; gone names
// the flags that went with it, and needs how a run without a terminal
// answers a command's question.
func confirmChanges(prev, c *commandspec.Command, gone string, needs func(c *commandspec.Command) string, set *changeSet) {
	may := func(breaks bool) func(kind, format string, args ...any) {
		if breaks {
			return set.breaks
		}
		return set.keeps
	}
	switch {
	case prev.Confirm == nil && c.Confirm == nil:
		return
	case prev.Confirm == nil:
		set.breaks(ChangeConfirm, "now asks to confirm%s; without a terminal it needs %s", whenText(c.Confirm), needs(c))
		return
	case c.Confirm == nil:
		may(gone != "")(ChangeConfirm, "no longer asks to confirm%s", gone)
		return
	}
	if was, now := whenText(prev.Confirm), whenText(c.Confirm); was != now {
		may(was != "")(ChangeConfirm, "asks to confirm%s, was%s", cmp.Or(now, " always"), cmp.Or(was, " always"))
	}
	if confirmFlag(prev) != confirmFlag(c) {
		set.breaks(ChangeConfirm, "without a terminal its confirmation needs %s, was %s%s", needs(c), needs(prev), gone)
	}
}

// whenText is the condition of a confirmation, or "" when it always asks.
func whenText(c *commandspec.Confirm) string {
	switch when := c.Condition(); {
	case when == "":
		return ""
	case c.If != nil:
		return " on " + when
	default:
		return " when `" + when + "`"
	}
}

// confirmFlag is the runner flag that answers a command's confirmation,
// by its default name, and what it takes.
func confirmFlag(c *commandspec.Command) string {
	if a := c.MatchArg(); a != nil {
		return commandspec.FlagConfirm + " with the value of " + commandspec.MatchLabel(a)
	}
	return commandspec.FlagYes
}

// confirmNeeds is confirmFlag as the command takes the flag under the
// app's settings ("--force"), or a terminal where it takes none.
func confirmNeeds(l *commandspec.List, c *commandspec.Command, mount commandspec.MountInput) string {
	key, value, _ := strings.Cut(confirmFlag(c), " ")
	f, ok := runnerSurface(l, c, mount)[key]
	if !ok {
		return "a terminal"
	}
	return strings.TrimSpace("--" + f.name + " " + value)
}
