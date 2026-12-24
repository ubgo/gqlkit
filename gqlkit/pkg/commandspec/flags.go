package commandspec

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// FlagSetting is how an app mounts one runner flag: its name, its
// one-letter short form, or off. The zero value keeps the default.
type FlagSetting struct {
	Name  string
	Short string
	Off   bool
	// Everywhere mounts the flag on every command, also where it does
	// nothing, so a script can pass it to any command: --yes on a command
	// that asks nothing is accepted and changes nothing. Only the flags in
	// EverywhereFlags take it.
	Everywhere bool
}

// ClashPrefix is put before a runner flag's name on a command that has a flag of
// that name itself: --cli-output beside the API's argument --output.
const ClashPrefix = "cli-"

// EverywhereFlags are the runner flags FlagSetting.Everywhere can put
// on every command: the ones that do nothing where they do not fit.
var EverywhereFlags = []string{FlagYes}

// FlagPattern is what a flag may be called.
var FlagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ShortPattern is what a short form may be: one ASCII letter or digit (pflag
// panics on a longer one).
var ShortPattern = regexp.MustCompile(`^[A-Za-z0-9]$`)

// CheckFlagSettings reports a setting that cannot be mounted: a key that is
// not a runner flag, Everywhere on a flag not in EverywhereFlags,
// Everywhere on a flag that is turned off, a Name that is not a plain flag
// name ("--q"), a Short that is not one ASCII letter or digit, and two
// runner flags with one name or one short form once the defaults are
// counted (a rename onto --dry-run, -o on --limit while --output keeps it),
// or with cobra's --help or -h.
func CheckFlagSettings(set map[string]FlagSetting) error {
	for _, k := range slices.Sorted(maps.Keys(set)) {
		f := set[k]
		switch {
		case !slices.Contains(GlobalFlagValues, k):
			return fmt.Errorf("Config.Flags[%q] is not a runner flag (one of %s)", k, strings.Join(GlobalFlagValues, ", "))
		case f.Everywhere && !slices.Contains(EverywhereFlags, k):
			return fmt.Errorf("Config.Flags[%q].Everywhere: only %s can be on every command", k, strings.Join(EverywhereFlags, ", "))
		case f.Everywhere && f.Off:
			return fmt.Errorf("Config.Flags[%q] sets both Everywhere and Off", k)
		case f.Name != "" && !FlagPattern.MatchString(f.Name):
			return fmt.Errorf("Config.Flags[%q].Name %q is not a flag name: letters, digits, '-', '_' and '.', without the leading dashes", k, f.Name)
		case f.Short != "" && !ShortPattern.MatchString(f.Short):
			return fmt.Errorf("Config.Flags[%q].Short %q must be one ASCII letter or digit", k, f.Short)
		}
	}
	names, shorts := map[string]string{FlagHelp: "cobra's help"}, map[string]string{"h": "cobra's help"}
	for _, k := range GlobalFlagValues {
		name, short, on := FlagFor(set, k)
		if _, named := set[k]; !on || k == FlagForce && !named {
			continue // --force is on risky commands alone, where a clash is told
		}
		by := fmt.Sprintf("Config.Flags[%q]", k)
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

// defaultShort are the runner flags' default short forms.
var defaultShort = map[string]string{FlagOutput: "o", FlagYes: "y"}

// FlagFor is the name and short form a runner flag gets with set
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

// ShowFlag is a flag as a person types it: "-y, --yes", or "--yes" with no
// short form.
func ShowFlag(name, short string) string {
	if short == "" {
		return "--" + name
	}
	return "-" + short + ", --" + name
}
