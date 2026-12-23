package commandspec

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The flags of the runner's built-in commands (describe, api graphql):
// the runner defines them under these names, and ListFlagGaps reads them
// to know where a translation flag cannot keep its name there.
const (
	DescribeFlagJSON = "json"
	DescribeFlagLlms = "llms"
	APIFlagQuery     = "query"
	APIFlagFile      = "file"
	APIFlagVar       = "var"
	// BuiltinAPIGraphQL is the full name of the raw API command.
	BuiltinAPIGraphQL = BuiltinAPI + " graphql"
)

// clashPrefixPattern keeps a clash name a plain long flag.
var clashPrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// CheckClashPrefix reports a clash prefix that would not make a plain long
// flag name; "" (the default, ClashPrefix) is fine.
func CheckClashPrefix(prefix string) error {
	if prefix != "" && !clashPrefixPattern.MatchString(prefix) {
		return fmt.Errorf("ClashPrefix %q must start with a letter and hold only lowercase letters, digits and hyphens (\"cli-\", \"x-\")", prefix)
	}
	return nil
}

// ListFlagGaps are the FlagGaps a mounted app has on the commands the list
// knows: every visible generated or custom command of the list whose
// flag's scope covers it (FlagInScope; a NoFlags drop is a gap), the bare
// group that runs a list command, api graphql when the list turns it on,
// and describe for a flag set Everywhere. It is what the runner's describe
// finds by reading its mounted command tree, less the commands only the
// app knows (its own commands, cobra's help and completion, the root).
// The generator writes llms.txt with it, so the generated page and
// `describe --llms` agree on every command the list has. Each flag's gaps
// are sorted by command.
func ListFlagGaps(l *List, set map[string]FlagSetting, clashPrefix string) map[string][]FlagGap {
	if clashPrefix == "" {
		clashPrefix = ClashPrefix
	}
	gaps := map[string][]FlagGap{}
	hidden := map[string]bool{}
	for _, c := range l.Commands {
		if c.Hidden {
			hidden[c.Name] = true
		}
	}
	listVerb := l.ListVerb
	if listVerb == "" {
		listVerb = DefaultQueryList
	}
	scoped := slices.Clone(l.Commands)
	if IsTrue(l.Agents.RawAPI) {
		scoped = append(scoped, APIGraphQL())
	}
	for _, c := range scoped {
		if hiddenName(c.Name, hidden) {
			continue
		}
		mounted := mountedTranslationFlags(l, c, set, clashPrefix, ownFlags(l, c))
		// A bare group runs its list command with that command's flags.
		group := ""
		if i := strings.LastIndex(c.Name, " "); i > 0 && c.Name[i+1:] == listVerb && c.Name != BuiltinAPIGraphQL {
			group = c.Name[:i]
		}
		for _, key := range GlobalFlagValues {
			name, short, on := FlagFor(set, key)
			if !on || !FlagInScope(l, c, key, set) {
				continue
			}
			if got := mounted[key]; got != ShowFlag(name, short) {
				gaps[key] = append(gaps[key], FlagGap{Command: l.App.Name + " " + c.Name, Flag: got})
				if group != "" {
					gaps[key] = append(gaps[key], FlagGap{Command: l.App.Name + " " + group, Flag: got})
				}
			}
		}
	}
	for _, b := range describeFlagGaps(l, set) {
		gaps[b.key] = append(gaps[b.key], b.gap)
	}
	for k := range gaps {
		SortFlagGaps(gaps[k])
	}
	return gaps
}

// SortFlagGaps sorts gaps by command, the order describe and llms.txt list
// them in.
func SortFlagGaps(gaps []FlagGap) {
	slices.SortStableFunc(gaps, func(a, b FlagGap) int { return cmp.Compare(a.Command, b.Command) })
}

// hiddenName reports whether a command, or a command its name is under
// ("item" for "item get"), is hidden.
func hiddenName(name string, hidden map[string]bool) bool {
	for {
		if hidden[name] {
			return true
		}
		i := strings.LastIndex(name, " ")
		if i < 0 {
			return false
		}
		name = name[:i]
	}
}

// mountedTranslationFlags is how the runner mounts each translation flag
// on a list command, by key ("-y, --yes", "--cli-yes", "--yes"); a flag it
// does not mount there is missing. It follows the runner's order and its
// rules: a name taken by the command's own flag gets the clash prefix (the
// short form stays where it is free), a short form taken by the command's
// own flag or an earlier one is dropped, a flag
// in NoFlags or one that does not fit is not mounted.
func mountedTranslationFlags(l *List, c *Command, set map[string]FlagSetting, clashPrefix string, own []ownFlag) map[string]string {
	names, shorts := map[string]bool{}, map[string]bool{}
	for _, f := range own {
		names[f.name] = true
		if f.short != "" {
			shorts[f.short] = true
		}
	}
	out := map[string]string{}
	for _, key := range GlobalFlagValues {
		name, short, on := FlagFor(set, key)
		if !on || !RunnerAddsWith(l, c, key, set) {
			continue
		}
		if names[name] {
			name = clashPrefix + name
			if names[name] {
				// Mount fails here, naming both.
				continue
			}
		}
		if short != "" && shorts[short] {
			short = ""
		}
		names[name] = true
		if short != "" {
			shorts[short] = true
		}
		out[key] = ShowFlag(name, short)
	}
	return out
}

// APIGraphQL is the runner's `api graphql` as a command: a custom command
// with its own --query, --file and --var. The runner mounts it from this,
// and RunnerAdds, ListFlagGaps and llms.txt read it, so they agree.
func APIGraphQL() *Command {
	return &Command{
		Name:    BuiltinAPIGraphQL,
		Kind:    KindCustom,
		Summary: "Send a GraphQL document; prints the data object",
		Doc:     "Sends any document through the app's sign-in and error mapping. It asks nothing: a mutation runs unconfirmed.",
		Custom: &CustomSpec{Mode: ModeAdd, Flags: map[string]*CustomFlag{
			APIFlagQuery: {Type: CustomFlagString, Doc: "GraphQL document"},
			APIFlagFile:  {Type: CustomFlagString, Doc: "file holding the document, or - for stdin"},
			APIFlagVar:   {Type: CustomFlagList, Doc: "variable NAME=VALUE, repeatable (JSON when it parses, else text)"},
		}},
	}
}

// builtinGap is one gap on a runner built-in command.
type builtinGap struct {
	key string
	gap FlagGap
}

// describeFlagGaps are describe's gaps of a flag set Everywhere: describe
// gets it only where neither its name nor its short form is taken (api
// graphql is checked with the list's commands).
func describeFlagGaps(l *List, set map[string]FlagSetting) []builtinGap {
	var out []builtinGap
	for _, key := range EverywhereFlags {
		if !Everywhere(set, key) {
			continue
		}
		name, _, _ := FlagFor(set, key)
		if IsTrue(l.Agents.Describe) && (name == DescribeFlagJSON || name == DescribeFlagLlms) {
			out = append(out, builtinGap{key, FlagGap{Command: l.App.Name + " " + BuiltinDescribe}})
		}
	}
	return out
}
