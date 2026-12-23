package commandgen

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// listChanges lists what changed from old to cur, command by command (by
// name), each command's changes in changeKinds order. A command found
// under its old name by an alias is compared with what runs there now.
func listChanges(old, cur *commandspec.List, mount commandspec.MountInput) []SummaryChange {
	var out []SummaryChange
	on := func(cmd string, tell func(set *changeSet)) {
		set := &changeSet{command: cmd}
		tell(set)
		out = append(out, set.summary()...)
	}
	on("", func(set *changeSet) { appChanges(old, cur, set) })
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
			commandChanges(inputs, prev, c, mount, set)
			for _, path := range namePaths(prev)[1:] {
				if now[path] == nil {
					set.breaks(ChangeCommandRemoved, "alias %q removed", path)
				} else if now[path] != c {
					set.breaks(ChangeCommandRemoved, "alias %q now runs %q", path, now[path].Name)
				}
			}
		})
	}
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

// appChanges reports what changed for every command: the exit code of an
// error, and how many items --all reads.
func appChanges(old, cur *commandspec.List, set *changeSet) {
	e, f := old.Errors, cur.Errors
	for _, m := range []struct {
		what     string
		was, now map[string]int
	}{{"error code", e.Exact, f.Exact}, {"error code prefix", e.Prefix, f.Prefix}, {"error code part", e.Segment, f.Segment}, {"HTTP status", e.HTTP, f.HTTP}} {
		codes := maps.Clone(m.was)
		if codes == nil {
			codes = map[string]int{}
		}
		maps.Copy(codes, m.now)
		for _, code := range sortedKeys(codes) {
			was, had := m.was[code]
			switch now, has := m.now[code]; {
			case had && has && was != now:
				set.breaks(ChangeExit, "%s %s exits %d, was %d", m.what, code, now, was)
			case !had:
				set.breaks(ChangeExit, "%s %s exits %d, was not set", m.what, code, now)
			case !has:
				set.breaks(ChangeExit, "%s %s has no exit code of its own, was %d", m.what, code, was)
			}
		}
	}
	if was, now := old.Paging.MaxItems, cur.Paging.MaxItems; was != 0 && now != 0 && was != now {
		add := set.keeps
		if now < was {
			add = set.breaks
		}
		add(ChangePaged, "--all stops at %d items, was %d", now, was)
	}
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
func commandChanges(inputs *inputDiffs, prev, c *commandspec.Command, mount commandspec.MountInput, set *changeSet) {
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
	surfaceChanges(was, now, fields.field, told, set)
	fields.report(set)
	confirmChanges(prev, c, unasked, set)
	answerChanged(old, cur, prev, c, unread, set)
	formatChanges(old, cur, prev, c, set)
	switch {
	case was.paging == "" && now.paging != "":
		set.breaks(ChangePaged, "now paged (%s); without --all a run sends one request, --all follows every page", now.paging)
	case was.paging != "" && now.paging == "":
		set.breaks(ChangeUnpaged, "no longer paged; a run sends one request%s", unpaged)
	}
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
// the flags that went with it.
func confirmChanges(prev, c *commandspec.Command, gone string, set *changeSet) {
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
		set.breaks(ChangeConfirm, "now asks to confirm%s; without a terminal it needs %s", whenText(c.Confirm), confirmFlag(c))
		return
	case c.Confirm == nil:
		may(gone != "")(ChangeConfirm, "no longer asks to confirm%s", gone)
		return
	}
	if was, now := whenText(prev.Confirm), whenText(c.Confirm); was != now {
		may(was != "")(ChangeConfirm, "asks to confirm%s, was%s", cmp.Or(now, " always"), cmp.Or(was, " always"))
	}
	if was, now := confirmFlag(prev), confirmFlag(c); was != now {
		set.breaks(ChangeConfirm, "without a terminal its confirmation needs %s, was %s%s", now, was, gone)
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

// confirmFlag is the flag that answers a command's confirmation.
func confirmFlag(c *commandspec.Command) string {
	if a := c.MatchArg(); a != nil {
		return "--" + commandspec.FlagConfirm + " with the value of " + commandspec.MatchLabel(a)
	}
	return "--" + commandspec.FlagYes
}

// formatChanges reports formats -o no longer takes, and another format in
// a pipe when none is named.
func formatChanges(old, cur *commandspec.List, prev, c *commandspec.Command, set *changeSet) {
	names := commandspec.FormatNames(cur, c)
	var gone []string
	for _, n := range commandspec.FormatNames(old, prev) {
		if !slices.Contains(names, n) {
			gone = append(gone, n)
		}
	}
	if len(gone) > 0 {
		set.breaks(ChangeFormat, "no longer prints %s", someNames(gone))
	}
	was, now := commandspec.DefaultFormat(old, prev, prev.List, false), commandspec.DefaultFormat(cur, c, c.List, false)
	if was != "" && now != "" && was != now {
		set.breaks(ChangeFormat, "prints %s in a pipe, was %s", now, was)
	}
}
