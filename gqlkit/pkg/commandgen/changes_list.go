package commandgen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// addChange records one change of a kind (the Change constants).
type addChange func(kind, format string, args ...any)

// listChanges lists what changed from old to cur, command by command (by
// name), each command's changes in changeKinds order. A command found
// under its old name by an alias is compared with what runs there now.
func listChanges(old, cur *commandspec.List, mount commandspec.MountInput) []SummaryChange {
	var out []SummaryChange
	on := func(cmd string) addChange {
		return func(kind, format string, args ...any) {
			out = append(out, SummaryChange{Kind: kind, Command: cmd, Text: cmd + ": " + fmt.Sprintf(format, args...)})
		}
	}
	was, now := runsAt(old), runsAt(cur)
	keeps := map[*commandspec.Command]string{} // a command that runs under an old command's name
	for _, prev := range old.Commands {
		c := now[prev.Name]
		if c == nil {
			on(prev.Name)(ChangeCommandRemoved, "removed")
			continue
		}
		if c.Name != prev.Name {
			keeps[c] = prev.Name
		}
		add := on(c.Name)
		commandChanges(old, cur, prev, c, mount, add)
		for _, path := range namePaths(prev)[1:] {
			if now[path] == nil {
				add(ChangeCommandRemoved, "alias %q removed", path)
			} else if now[path] != c {
				add(ChangeCommandRemoved, "alias %q now runs %q", path, now[path].Name)
			}
		}
	}
	for _, c := range cur.Commands {
		switch prev := was[c.Name]; {
		case prev == nil && keeps[c] != "":
			on(c.Name)(ChangeCommandAdded, "added; %q still runs it", keeps[c])
		case prev == nil:
			on(c.Name)(ChangeCommandAdded, "added")
		case prev.Name != c.Name && now[prev.Name] != c:
			on(c.Name)(ChangeCommandAdded, "added; it was an alias of %q", prev.Name)
		}
	}
	groups := cur.GroupPaths()
	for _, group := range old.GroupPaths() {
		for _, a := range old.Groups[group] {
			if slices.Contains(groups, group) && !slices.Contains(cur.Groups[group], a) {
				on(group)(ChangeCommandRemoved, "alias %q removed", a)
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
func commandChanges(old, cur *commandspec.List, prev, c *commandspec.Command, mount commandspec.MountInput, add addChange) {
	was, now := commandSurface(old, prev, mount), commandSurface(cur, c, mount)
	surfaceChanges(was, now, add)
	for _, a := range c.Args {
		if before := argOf(prev, a); before != nil && a.Flag != "" {
			(&nested{old: old.Inputs, cur: cur.Inputs, prev: prev, now: c, whole: a.Name, add: add, at: "--" + a.Flag}).
				compare("", before.Type, a.Type, nil)
		}
	}
	confirmChanges(prev, c, add)
	answerChanged(prev, c, add)
	formatChanges(old, cur, prev, c, add)
	switch {
	case was.paging == "" && now.paging != "":
		add(ChangePaged, "now paged (%s); without --all a run sends one request, --all follows every page", now.paging)
	case was.paging != "" && now.paging == "":
		add(ChangeUnpaged, "no longer paged; a run sends one request, --all is gone")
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
// asks on another condition or with another value typed back.
func confirmChanges(prev, c *commandspec.Command, add addChange) {
	switch {
	case prev.Confirm == nil && c.Confirm == nil:
		return
	case prev.Confirm == nil:
		add(ChangeConfirm, "now asks to confirm%s; without a terminal it needs %s", whenText(c.Confirm), confirmFlag(c))
		return
	case c.Confirm == nil:
		add(ChangeConfirm, "no longer asks to confirm")
		return
	}
	if was, now := whenText(prev.Confirm), whenText(c.Confirm); was != now {
		add(ChangeConfirm, "asks to confirm%s, was%s", cmp.Or(now, " always"), cmp.Or(was, " always"))
	}
	if was, now := confirmFlag(prev), confirmFlag(c); was != now {
		add(ChangeConfirm, "without a terminal its confirmation needs %s, was %s", now, was)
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
func formatChanges(old, cur *commandspec.List, prev, c *commandspec.Command, add addChange) {
	names := commandspec.FormatNames(cur, c)
	var gone []string
	for _, n := range commandspec.FormatNames(old, prev) {
		if !slices.Contains(names, n) {
			gone = append(gone, n)
		}
	}
	if len(gone) > 0 {
		add(ChangeFormat, "no longer prints %s", someNames(gone))
	}
	was, now := commandspec.DefaultFormat(old, prev, prev.List, false), commandspec.DefaultFormat(cur, c, c.List, false)
	if was != "" && now != "" && was != now {
		add(ChangeFormat, "prints %s in a pipe, was %s", now, was)
	}
}
