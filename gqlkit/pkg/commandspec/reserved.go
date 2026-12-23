package commandspec

import (
	"slices"
	"strings"
)

// Top-level words cobra owns: the completion command it adds to a root
// that has none of that name, and the two it answers the shell with.
const (
	BuiltinCompletion = "completion"
	shellComplete     = "__complete"
	shellCompleteBare = "__completeNoDesc"
)

// ReservedWords are the top-level words no command of the list may take:
// cobra's help and completion commands and the runner's describe and api
// where the list has them on.
func ReservedWords(l *List) []string {
	out := []string{FlagHelp, BuiltinCompletion, shellComplete, shellCompleteBare}
	if IsTrue(l.Agents.Describe) {
		out = append(out, BuiltinDescribe)
	}
	if IsTrue(l.Agents.RawAPI) {
		out = append(out, BuiltinAPI)
	}
	return out
}

// ReservedWord is the reserved word a path of the list takes, as a command,
// a group or an alias, or "". A command the app writes in Go (ModeAdd) may
// be its own completion: cobra then adds none. c is the path's command, nil
// for a group's alias.
func ReservedWord(l *List, c *Command, path string) string {
	word, _, _ := strings.Cut(path, " ")
	if !slices.Contains(ReservedWords(l), word) {
		return ""
	}
	if word == BuiltinCompletion && c != nil && c.Custom != nil && c.Custom.Mode == ModeAdd {
		return ""
	}
	return word
}
