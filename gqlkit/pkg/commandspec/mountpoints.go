package commandspec

import "strings"

// MountPoint is one path of the command tree that runs a command of the
// list: the command's own name, or the group that runs it when no verb is
// given.
type MountPoint struct {
	Path    string // without the app's name: "item list", or "item"
	Command *Command
	Bare    bool // Path is the group, not the command
	// Hidden: help and llms.txt leave the path out. A group is hidden only
	// when every command under it is, so `item` may be visible, and run
	// `item list`, where `item list` itself is hidden.
	Hidden bool
}

// MountPoints are the paths that run the list's commands, in the list's
// order. The runner mounts the bare groups from it, and ListFlagGaps reads
// it for the generated llms.txt, so both have the same paths, hidden the
// same way.
func (l *List) MountPoints() []MountPoint {
	verb := l.ListVerb
	if verb == "" {
		verb = DefaultQueryList
	}
	visible := map[string]bool{}
	for _, g := range l.GroupPaths() {
		visible[g] = true
	}
	var out []MountPoint
	for _, c := range l.Commands {
		if c == nil {
			continue
		}
		out = append(out, MountPoint{Path: c.Name, Command: c, Hidden: c.Hidden})
		if i := strings.LastIndex(c.Name, " "); i > 0 && c.Name[i+1:] == verb {
			g := c.Name[:i]
			out = append(out, MountPoint{Path: g, Command: c, Bare: true, Hidden: !visible[g]})
		}
	}
	return out
}
