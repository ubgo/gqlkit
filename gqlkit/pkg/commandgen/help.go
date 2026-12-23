package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// RequireHelp fails generation when a visible command or flag has no help
// text, naming each one (MissingHelp). Without it nothing is checked; an
// app turns it on so a new schema argument with no description cannot
// ship as a flag with an empty line in --help.
func RequireHelp() Option {
	return func(o *options) { o.requireHelp = true }
}

// MissingHelp lists every visible group and command with no summary and every flag
// or positional argument it shows with no help of its own, as
// "<command>: --<flag> has no help". Hidden commands, flags filled by a
// value or resolver, hidden flags and flags whose help the runner writes
// (a secret's --<flag>-stdin, the global --limit) are left out. A value's
// flag counts once, on the first command that shows it.
func MissingHelp(l *commandspec.List) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	seenValue := map[string]bool{}
	seenGroup := map[string]bool{}
	for _, c := range l.Commands {
		if c == nil || c.Hidden {
			continue
		}
		words := strings.Fields(c.Name)
		for i := 1; i < len(words); i++ {
			g := strings.Join(words[:i], " ")
			if !seenGroup[g] && strings.TrimSpace(l.GroupSummaries[g]) == "" {
				add("%s: the group has no summary", g)
			}
			seenGroup[g] = true
		}
		if strings.TrimSpace(c.Summary) == "" {
			add("%s: the command has no summary", c.Name)
		}
		for _, a := range c.Args {
			if a.Source != nil || a.HiddenFlag || a.Secret || a.Global != "" {
				continue
			}
			if strings.TrimSpace(a.Doc) != "" {
				continue
			}
			switch {
			case a.Positional > 0:
				add("%s: argument %s has no help", c.Name, commandspec.EnvName(a.Name))
			case a.Flag != "":
				add("%s: --%s has no help", c.Name, a.Flag)
			}
		}
		for _, name := range c.Values {
			v := l.Values[name]
			if v == nil || commandspec.OrDefault(v.Flag, "") == "" || seenValue[name] {
				continue
			}
			seenValue[name] = true
			if strings.TrimSpace(v.Doc) == "" {
				add("%s: --%s (value %s) has no help", c.Name, *v.Flag, name)
			}
		}
		if c.Custom != nil {
			for _, n := range slices.Sorted(maps.Keys(c.Custom.Flags)) {
				if f := c.Custom.Flags[n]; f != nil && strings.TrimSpace(f.Doc) == "" {
					add("%s: --%s has no help", c.Name, n)
				}
			}
		}
	}
	return out
}

// checkHelp is RequireHelp's check, after the hooks.
func (g *generator) checkHelp() error {
	if !g.opts.requireHelp {
		return nil
	}
	missing := MissingHelp(g.list)
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("RequireHelp: %d without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):\n  %s", len(missing), strings.Join(missing, "\n  "))
}
