package commandgen

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// shellSigns are the characters a shell reads for itself: a word that
// holds one is never the word a person typed.
const shellSigns = "\\'\"`$&|;<>()[]{}*?!#~^"

// wordFault is why a word of a command line can never be typed as it is,
// or "". Capitals and letters of any script are fine.
func wordFault(w string) string {
	switch {
	case w == "":
		return "is empty"
	case strings.HasPrefix(w, "-"):
		return "starts with a dash, so it reads as a flag"
	case strings.ContainsFunc(w, unicode.IsSpace):
		return "holds a blank"
	case strings.ContainsFunc(w, unicode.IsControl):
		return "holds a control character"
	}
	if i := strings.IndexAny(w, shellSigns); i >= 0 {
		return fmt.Sprintf("holds %q, which a shell reads for itself", w[i:i+1])
	}
	return ""
}

// namesFit checks a command's name and aliases, that an added command has
// no arguments nobody reads, and the names of its own formats.
func (g *generator) namesFit(c *commandspec.Command) []error {
	var errs []error
	for _, w := range strings.Fields(c.Name) {
		if why := wordFault(w); why != "" {
			errs = append(errs, misfit("Name", "%q %s", w, why))
		}
	}
	group := parentPath(c.Name)
	for _, a := range c.Aliases {
		word := a[strings.LastIndex(a, " ")+1:]
		if parent := parentPath(a); parent != "" && parent != group {
			errs = append(errs, misfit("Aliases", "%q is not beside the command: an alias is one word in the command's group (%q gives %q)", a, word, strings.TrimSpace(group+" "+word)))
		} else if why := wordFault(word); why != "" {
			errs = append(errs, misfit("Aliases", "%q %s", a, why))
		}
	}
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd && len(c.Args) > 0 {
		var names []string
		for _, a := range c.Args {
			names = append(names, a.Name)
		}
		errs = append(errs, misfit("Custom", "mode %s takes Positional and Flags, not Args (%s); on a generated command, use %s or %s", commandspec.ModeAdd, someNames(names), commandspec.ModeReplace, commandspec.ModeWrap))
	}
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd && c.Output != nil && c.Output.FormatFlag != "" {
		errs = append(errs, misfit("Output.FormatFlag", "mode %s takes no --%s from it; name the flag in Custom.Flags", commandspec.ModeAdd, c.Output.FormatFlag))
	}
	for _, a := range c.Args {
		if a.Global != "" && a.Global != commandspec.FlagLimit {
			errs = append(errs, inside("argument "+a.Name+": ", misfit("Global", "%q fills nothing; only %s does", a.Global, commandspec.FlagLimit)))
		}
		if a.Short != "" && a.Flag == "" {
			errs = append(errs, inside("argument "+a.Name+": ", misfit("Short", "-%s needs a flag", a.Short)))
		}
	}
	if o := c.Output; o != nil {
		errs = append(errs, columnWidths("Output", o.Columns)...)
		errs = append(errs, formatNames(o.Define)...)
	}
	return errs
}

// listNamesFit checks the names of the list's own settings: group aliases,
// formats and values.
func (g *generator) listNamesFit() []error {
	var errs []error
	l := g.list
	for _, group := range sortedKeys(l.Groups) {
		at := fmt.Sprintf("Groups[%q]", group)
		for _, a := range l.Groups[group] {
			if strings.Contains(strings.TrimSpace(a), " ") {
				errs = append(errs, misfit(at, "%q is not one word; a group's other name stands beside it", a))
			} else if why := wordFault(a); why != "" {
				errs = append(errs, misfit(at, "%q %s", a, why))
			}
		}
	}
	for _, name := range sortedKeys(l.Values) {
		at := fmt.Sprintf("Values[%q]", name)
		if name == "" {
			errs = append(errs, misfit(at, "a name is needed"))
		}
		if v := l.Values[name]; v.Short != "" && commandspec.OrDefault(v.Flag, "") == "" {
			errs = append(errs, misfit(at+".Short", "-%s needs a flag", v.Short))
		}
	}
	return append(errs, formatNames(l.Output.Formats)...)
}

// formatNames checks the names formats are asked for with (-o <name>) and
// the widths of their columns.
func formatNames(defs map[string]*commandspec.Format) []error {
	var errs []error
	for _, name := range sortedKeys(defs) {
		if why := wordFault(name); why != "" {
			errs = append(errs, fmt.Errorf("the format name %q %s", name, why))
		}
		errs = append(errs, columnWidths("format "+name, defs[name].Columns)...)
	}
	return errs
}

func columnWidths(where string, cols []commandspec.Column) []error {
	i := slices.IndexFunc(cols, func(c commandspec.Column) bool { return c.Width < 0 })
	if i < 0 {
		return nil
	}
	return one(misfit(where+": column "+cols[i].Title+": Width", "%d; it must be 0 (no limit) or more", cols[i].Width))
}
