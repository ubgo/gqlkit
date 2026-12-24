package commandspec

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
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
	APIFlagVarStdin  = "var-stdin"
	// BuiltinAPIGraphQL is the full name of the raw API command.
	BuiltinAPIGraphQL = BuiltinAPI + " graphql"
	// LookupCommand and ResolveCommand (with the argument's key after it)
	// are the names a lookup's request goes by, for hooks and Send: a
	// value's fallback or a Query lookup, and an argument's Resolve.
	LookupCommand  = "lookup"
	ResolveCommand = "resolve "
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
// knows: every visible list command (and api graphql when the list turns
// it on) that takes a flag otherwise than the app's flag list shows it
// although the flag's scope covers it (MountedFlag.Gap: a NoFlags drop, a
// clash name, a lost short form), the visible bare group that runs a list
// command (hidden itself or not: MountPoints), and describe for a flag set
// Everywhere. Each comes from MountFlags, the set the runner mounts. The
// runner's describe lists the same gaps from what it mounted, plus those of
// the commands only the app knows (its own commands, cobra's help and
// completion, the root). The generator writes llms.txt with it, so the generated page and `describe --llms` agree on
// every command the list has. Each flag's gaps are sorted by command.
func ListFlagGaps(l *List, set map[string]FlagSetting, clashPrefix string) map[string][]FlagGap {
	l = withoutNil(l)
	gaps := map[string][]FlagGap{}
	add := func(m FlagMount, command string) {
		for _, f := range m.Flags {
			if got, ok := f.Gap(); ok {
				gaps[f.Key] = append(gaps[f.Key], FlagGap{Command: l.App.Name + " " + command, Flag: got})
			}
		}
	}
	points := l.MountPoints()
	if IsTrue(l.Agents.RawAPI) {
		points = append(points, MountPoint{Path: BuiltinAPIGraphQL, Command: APIGraphQL()})
	}
	for _, p := range points {
		if !p.Hidden {
			add(MountFlags(MountInput{List: l, Command: p.Command, Flags: set, ClashPrefix: clashPrefix}), p.Path)
		}
	}
	if IsTrue(l.Agents.Describe) {
		// describe has --json and --llms, no short forms.
		taken := func(name, _ string) bool { return name == DescribeFlagJSON || name == DescribeFlagLlms }
		add(MountFlags(MountInput{List: l, Flags: set, Taken: taken}), BuiltinDescribe)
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

// APIGraphQL is the runner's `api graphql` as a command: a custom command
// with its own --query, --file and --var. The runner mounts it from this,
// and MountFlags, ListFlagGaps and llms.txt read it, so they agree.
func APIGraphQL() *Command {
	return &Command{
		Name:    BuiltinAPIGraphQL,
		Kind:    KindCustom,
		Summary: "Send a GraphQL document; prints the data object",
		Doc:     "Sends any document through the app's sign-in and error mapping. It asks nothing: a mutation runs unconfirmed.",
		Custom: &CustomSpec{Mode: ModeAdd, Flags: map[string]*CustomFlag{
			APIFlagQuery:    {Type: CustomFlagString, Doc: "GraphQL document"},
			APIFlagFile:     {Type: CustomFlagString, Doc: "file holding the document, or - for stdin"},
			APIFlagVar:      {Type: CustomFlagList, Doc: "variable NAME=VALUE, repeatable (text for a String or ID variable, else JSON when it parses, else text); not for a secret argument"},
			APIFlagVarStdin: {Type: CustomFlagString, Doc: "variable NAME whose value is read from stdin (a secret argument's)"},
		}},
	}
}
