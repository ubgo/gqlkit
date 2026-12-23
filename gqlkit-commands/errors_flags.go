package commands

import (
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// flagRuleFailure is the usage error of a rule the app set on flags of its
// own (required, or a group of them) that this command line breaks: cobra
// checks those after the pre-runs, so nothing else tells its refusal from an
// error of the app's. nil when err is none.
func flagRuleFailure(cmd *cobra.Command, err error) *Error {
	if cmd == nil || cmd.DisableFlagParsing {
		return nil
	}
	said := func(rule error) bool { return rule != nil && rule.Error() == err.Error() }
	path := specText(cmd.CommandPath())
	if said(cmd.ValidateRequiredFlags()) {
		var missing []string
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			if flagRequired(f) && !f.Changed {
				missing = append(missing, "--"+f.Name)
			}
		})
		if len(missing) == 1 {
			return usage("%s: %s is required", path, joined(missing, ", "))
		}
		return usage("%s: %s are required", path, joined(missing, ", "))
	}
	if !said(cmd.ValidateFlagGroups()) {
		return nil
	}
	// Flag names only, never a value.
	msg := err.Error()
	if m := cobraTogether.FindStringSubmatch(msg); m != nil {
		return usage("%s: %s go together; %s is missing", path, flagNames(m[1]), flagNames(m[2]))
	}
	if m := cobraOneOf.FindStringSubmatch(msg); m != nil {
		return usage("%s: one of %s is required", path, flagNames(m[1]))
	}
	if m := cobraExclusive.FindStringSubmatch(msg); m != nil {
		return usage("%s: %s cannot be given together", path, flagNames(m[1]))
	}
	return usage("%s: the flags given do not go together; run `%s --help`", path, path)
}

// flagRequired reports whether cobra refuses a command line without f.
func flagRequired(f *pflag.Flag) bool {
	return slices.Contains(f.Annotations[cobra.BashCompOneRequiredFlag], "true")
}

// cobraTogether, cobraOneOf and cobraExclusive read cobra's refusals of a
// group of flags, which hold the flags' names.
var (
	cobraTogether  = regexp.MustCompile(`^if any flags in the group \[(.*)\] are set they must all be set; missing \[(.*)\]$`)
	cobraOneOf     = regexp.MustCompile(`^at least one of the flags in the group \[(.*)\] is required$`)
	cobraExclusive = regexp.MustCompile(`^if any flags in the group \[.*\] are set none of the others can be; \[(.*)\] were all set$`)
)

// flagNames are the names cobra lists ("org team") as flags: --org, --team.
func flagNames(list string) specText {
	names := strings.Fields(list)
	for i, n := range names {
		names[i] = "--" + n
	}
	return joined(names, ", ")
}
