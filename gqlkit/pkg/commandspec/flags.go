package commandspec

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// FlagSetting is how an app mounts one translation flag: its name, its
// one-letter short form, or off. The zero value keeps the default.
type FlagSetting struct {
	Name  string
	Short string
	Off   bool
	// Everywhere mounts the flag on every command, also where it does
	// nothing, so a script can pass it to any command: --yes on a command
	// that asks nothing is accepted and changes nothing. With the runner
	// that is every command under the app's root, the app's own included,
	// but one that already has a flag of that name or short form. Only the
	// flags in EverywhereFlags take it. The clash rule and NoFlags still
	// apply.
	Everywhere bool
}

// EverywhereFlags are the translation flags FlagSetting.Everywhere can put
// on every command: the ones that do nothing where they do not fit.
var EverywhereFlags = []string{FlagYes}

// shortPattern is a translation flag's short form: one ASCII letter or
// digit (pflag panics on a longer one).
var shortPattern = regexp.MustCompile(`^[A-Za-z0-9]$`)

// CheckFlagSettings reports a setting that cannot be mounted: a key that is
// not a translation flag, Everywhere on a flag not in EverywhereFlags,
// Everywhere on a flag that is turned off, a Name that is not a plain flag
// name ("--q"), a Short that is not one ASCII letter or digit, and two
// translation flags with one name or one short form once the defaults are
// counted (a rename onto --dry-run, -o on --limit while --output keeps it),
// or with cobra's --help or -h.
func CheckFlagSettings(set map[string]FlagSetting) error {
	for _, k := range slices.Sorted(maps.Keys(set)) {
		f := set[k]
		switch {
		case !slices.Contains(GlobalFlagValues, k):
			return fmt.Errorf("Options.Flags[%q] is not a translation flag (one of %s)", k, strings.Join(GlobalFlagValues, ", "))
		case f.Everywhere && !slices.Contains(EverywhereFlags, k):
			return fmt.Errorf("Options.Flags[%q].Everywhere: only %s can be on every command", k, strings.Join(EverywhereFlags, ", "))
		case f.Everywhere && f.Off:
			return fmt.Errorf("Options.Flags[%q] sets both Everywhere and Off", k)
		case f.Name != "" && !flagPattern.MatchString(f.Name):
			return fmt.Errorf("Options.Flags[%q].Name %q is not a flag name: letters, digits, '-', '_' and '.', without the leading dashes", k, f.Name)
		case f.Short != "" && !shortPattern.MatchString(f.Short):
			return fmt.Errorf("Options.Flags[%q].Short %q must be one ASCII letter or digit", k, f.Short)
		}
	}
	names, shorts := map[string]string{FlagHelp: "cobra's help"}, map[string]string{helpShort: "cobra's help"}
	for _, k := range GlobalFlagValues {
		name, short, on := FlagFor(set, k)
		if !on {
			continue
		}
		by := fmt.Sprintf("Options.Flags[%q]", k)
		if taken, ok := names[name]; ok {
			return fmt.Errorf("%s and %s both take the flag --%s; give one another Name", taken, by, name)
		}
		names[name] = by
		if short == "" {
			continue
		}
		if taken, ok := shorts[short]; ok {
			return fmt.Errorf("%s and %s both take the short flag -%s; give one another Short", taken, by, short)
		}
		shorts[short] = by
	}
	return nil
}

// Everywhere reports whether set puts flag on every command of the app.
func Everywhere(set map[string]FlagSetting, flag string) bool {
	f, ok := set[flag]
	return ok && f.Everywhere && !f.Off && slices.Contains(EverywhereFlags, flag)
}

// defaultShort are the translation flags' default short forms.
var defaultShort = map[string]string{FlagOutput: "o", FlagYes: "y"}

// FlagFor is the name and short form a translation flag gets with set
// (nil set: the defaults); on is false when it is turned off.
func FlagFor(set map[string]FlagSetting, flag string) (name, short string, on bool) {
	name, short = flag, defaultShort[flag]
	if f, ok := set[flag]; ok {
		if f.Off {
			return "", "", false
		}
		if f.Name != "" {
			name = f.Name
		}
		if f.Short != "" {
			short = f.Short
		}
	}
	return name, short, true
}

// HasMatch reports whether a command of the list has a confirmation that
// asks for a value typed back (Confirm.Match). Without one no command
// takes --confirm.
func HasMatch(l *List) bool {
	return l != nil && slices.ContainsFunc(l.Commands, func(c *Command) bool { return c.MatchArg() != nil })
}

// HasSecretFields reports whether the list declares secret answer fields
// (List.Secrets.Fields). Without one nothing is ever masked: no command
// gets --show-secrets, and llms.txt and describe say nothing of masking.
func HasSecretFields(l *List) bool { return l != nil && len(l.Secrets.Fields) > 0 }

// ListTranslationFlags is TranslationFlagList for one list: the flags some
// command of it can take, so --show-secrets only when HasSecretFields and
// --confirm only when a confirmation asks for a value typed back
// (HasMatch). llms.txt and describe list the app's flags by it.
func ListTranslationFlags(l *List, set map[string]FlagSetting) []TranslationFlag {
	var out []TranslationFlag
	for _, f := range TranslationFlagList(set) {
		if f.Key == FlagShowSecrets && !HasSecretFields(l) || f.Key == FlagConfirm && !HasMatch(l) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// TranslationFlag is one translation flag as an app mounts it: Key is its
// default name (FlagYes), Flag how it is shown ("-y, --yes"), Doc where it
// appears.
type TranslationFlag struct{ Key, Flag, Doc string }

// FlagGap is a command of a mounted app that takes a translation flag
// otherwise than TranslationFlag.Flag shows it: Flag is how it takes it
// ("--yes" when -y is the command's own, "--cli-yes" next to an API
// argument named yes), "" when it does not take it at all. Command is the
// command's full path ("acme login").
type FlagGap struct {
	Command string `json:"command"`
	Flag    string `json:"flag,omitempty"`
}

// ShowFlag is a flag as TranslationFlag.Flag and FlagGap.Flag show it:
// "-y, --yes", or "--yes" with no short form.
func ShowFlag(name, short string) string {
	if short == "" {
		return "--" + name
	}
	return "-" + short + ", --" + name
}

// TranslationFlags describes the flags the runner adds to generated
// commands, named as set gives them, as [flag, doc] pairs, each saying
// where it appears; the runner's describe uses the same list. On a command
// whose own API argument takes one of these names, the argument keeps it
// and the runner's flag is --cli-<name> there.
func TranslationFlags(set map[string]FlagSetting) [][2]string {
	var out [][2]string
	for _, f := range TranslationFlagList(set) {
		out = append(out, [2]string{f.Flag, f.Doc})
	}
	return out
}

// TranslationFlagList is TranslationFlags with each flag's key.
func TranslationFlagList(set map[string]FlagSetting) []TranslationFlag {
	docs := map[string]string{
		FlagOutput:      "output format",
		FlagJSON:        JSONFlagHelp(FlagFor(set, FlagOutput)),
		FlagJQ:          "jq expression over the answer",
		FlagSelect:      "GraphQL selection that replaces the default (commands whose answer has fields)",
		FlagAll:         "follow every page (paged commands)",
		FlagLimit:       "give the first N items, following the pages (paged commands)",
		FlagYes:         "answer yes to confirmations (commands that confirm)",
		FlagConfirm:     "the value a confirmation asks to be typed back (commands that ask for one)",
		FlagDryRun:      "print the request, send nothing",
		FlagShowSecrets: "print secret fields unmasked (commands with secret fields)",
		FlagNoHeaders:   "tables without a header row (commands with tables)",
	}
	var out []TranslationFlag
	for _, f := range GlobalFlagValues {
		name, short, on := FlagFor(set, f)
		if !on {
			continue
		}
		doc := docs[f]
		if Everywhere(set, f) {
			doc = everywhereDocs[f]
		}
		out = append(out, TranslationFlag{Key: f, Flag: ShowFlag(name, short), Doc: doc})
	}
	return out
}

// JSONFlagHelp is the help of --json beside an output flag of this name
// and short form, as the app named it: "-F json" after -o was renamed to
// -F, no other flag where the output flag is off.
func JSONFlagHelp(output, short string, on bool) string {
	switch {
	case !on:
		return "compact JSON on one line"
	case short != "":
		return "compact JSON (-" + short + " json on one line)"
	}
	return "compact JSON (--" + output + " json on one line)"
}

// everywhereDocs say where a flag set Everywhere appears.
var everywhereDocs = map[string]string{
	FlagYes: "answer yes to confirmations (every command; does nothing where nothing asks)",
}
