package commandgen

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// RequireHelp fails generation when a visible command or flag has no help
// text, naming each one (MissingHelp).
func RequireHelp() Option {
	return func(o *options) { o.requireHelp = true }
}

// MissingHelp lists every visible group and command with no summary and
// every flag or word with no help of its own, as "<command>: --<flag> has no
// help". What the app fills and the JSON of a whole object, whose help says
// its type, are left out.
func MissingHelp(l *commandspec.List) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	for _, g := range l.GroupPaths() {
		if strings.TrimSpace(l.GroupSummaries[g]) == "" {
			add("%s: the group has no summary", g)
		}
	}
	for _, c := range l.Commands {
		if c.Hidden {
			continue
		}
		if strings.TrimSpace(c.Summary) == "" {
			add("%s: the command has no summary", c.Name)
		}
		for _, a := range c.Args {
			switch {
			case strings.TrimSpace(a.Doc) != "" || a.Kind == commandspec.ArgObject:
			case a.Positional > 0:
				add("%s: argument %s has no help", c.Name, commandspec.EnvName(a.Name))
			case a.Flag != "":
				add("%s: --%s has no help", c.Name, typedFlag(a))
			}
		}
		if c.Custom != nil {
			for _, n := range sortedKeys(c.Custom.Flags) {
				if f := c.Custom.Flags[n]; f != nil && strings.TrimSpace(f.Doc) == "" {
					add("%s: --%s has no help", c.Name, n)
				}
			}
		}
	}
	return out
}
