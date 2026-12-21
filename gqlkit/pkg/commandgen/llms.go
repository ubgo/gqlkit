package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Llms writes the llms.txt page of an app with the translation flags under
// their default names: what it does, the flags, values, every visible
// command with its flags and an example, output and error rules, and the
// exit codes. The runner prints the same page with `describe --llms`,
// with the flag names the app chose (LlmsWith).
func Llms(l *commandspec.List) string { return LlmsWith(l, nil) }

// FlagName is how an app mounts one translation flag: its name, its
// one-letter short form, or off. The zero value keeps the default.
type FlagName struct {
	Name  string
	Short string
	Off   bool
}

// defaultShort are the translation flags' default short forms.
var defaultShort = map[string]string{commandspec.FlagOutput: "o", commandspec.FlagYes: "y"}

// FlagFor is the name and short form a translation flag gets with set
// (nil set: the defaults); on is false when it is turned off.
func FlagFor(set map[string]FlagName, flag string) (name, short string, on bool) {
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

// LlmsWith is Llms with the translation flags named as set gives them.
func LlmsWith(l *commandspec.List, set map[string]FlagName) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	name := l.App.Name
	w("# %s\n\n", name)
	if l.App.Summary != "" {
		w("> %s\n\n", strings.TrimSuffix(l.App.Summary, ".")+".")
	}
	w("Sign-in, the server address and the app's own flags are described by `%s --help`.\n", name)
	w("Every command prints JSON when piped; errors are one JSON line on stderr; exit codes are listed at the end.\n")
	yes, _, _ := FlagFor(set, commandspec.FlagYes)
	w("Nothing ever prompts when stdin is not a terminal: pass --%s for commands that ask, and secrets through their --<flag>-stdin flag.\n\n", yes)

	w("## Flags of every generated command\n\n")
	for _, f := range TranslationFlags(set) {
		w("- `%s`: %s\n", f[0], f[1])
	}
	w("\n")

	if len(l.Values) > 0 {
		w("## Values\n\nShared settings, filled from (first wins): flag, the app's own settings, default, lookup.\n\n")
		for _, n := range slices.Sorted(maps.Keys(l.Values)) {
			v := l.Values[n]
			var src []string
			if f := commandspec.OrDefault(v.Flag, ""); f != "" {
				s := "--" + f
				if v.Short != "" {
					s += " (-" + v.Short + ")"
				}
				src = append(src, s)
			}
			if v.Default != nil {
				src = append(src, "default "+strconv.Quote(*v.Default))
			}
			if v.Fallback != nil {
				src = append(src, "a lookup")
			}
			line := "- `" + n + "`"
			if v.Doc != "" {
				line += ": " + v.Doc
			}
			if len(src) > 0 {
				line += " (" + strings.Join(src, ", ") + ")"
			}
			w("%s\n", line)
		}
		w("\n")
	}

	w("## Commands\n\n")
	for _, c := range l.Commands {
		if c.Hidden {
			continue
		}
		usage := name + " " + c.Name
		for _, a := range c.Args {
			if a.Positional > 0 {
				p := commandspec.EnvName(a.Name)
				if a.Variadic {
					p += "..."
				}
				usage += " " + p
			}
		}
		if c.Custom != nil {
			for _, p := range c.Custom.Positional {
				usage += " " + p
			}
			if c.Custom.Passthrough {
				usage += " -- ARGS"
			}
		}
		w("### `%s`\n\n", usage)
		if c.Summary != "" {
			w("%s\n\n", c.Summary)
		}
		if c.Doc != "" && c.Doc != c.Summary {
			w("%s\n\n", c.Doc)
		}
		var flags []string
		for _, a := range c.Args {
			switch {
			case a.Positional > 0:
				flags = append(flags, positionalDoc(a))
			case a.Flag == "" || a.HiddenFlag:
				continue
			default:
				flags = append(flags, argDoc(a))
			}
		}
		if c.Custom != nil {
			for _, fl := range slices.Sorted(maps.Keys(c.Custom.Flags)) {
				d := c.Custom.Flags[fl]
				flags = append(flags, fmt.Sprintf("`--%s` (%s)%s", fl, d.Type, docSuffix(d.Doc)))
			}
		}
		for _, v := range c.Values {
			if val := l.Values[v]; val != nil && commandspec.OrDefault(val.Flag, "") != "" {
				flags = append(flags, fmt.Sprintf("`--%s` value %s", *val.Flag, v))
			}
		}
		for _, f := range flags {
			w("- %s\n", f)
		}
		if len(flags) > 0 {
			w("\n")
		}
		// A translation flag whose name an API argument of this command
		// takes is --cli-<name> here (the runner's clash rule).
		own := map[string]bool{}
		for _, a := range c.Args {
			if a.Flag != "" {
				own[a.Flag] = true
			}
		}
		runnerFlag := func(flag string) string {
			n, _, _ := FlagFor(set, flag)
			if own[n] {
				return commandspec.ClashPrefix + n
			}
			return n
		}
		var renamed []string
		for _, f := range commandspec.GlobalFlagValues {
			n, _, on := FlagFor(set, f)
			switch {
			case !on || !own[n]:
			case RunnerAdds(c, f):
				renamed = append(renamed, fmt.Sprintf("`--%s` is the API's argument; the runner's is `--%s%s` here", n, commandspec.ClashPrefix, n))
			default:
				renamed = append(renamed, fmt.Sprintf("`--%s` is the API's argument", n))
			}
		}
		if len(renamed) > 0 {
			w("%s.\n\n", strings.Join(renamed, "; "))
		}
		if c.Confirm != nil {
			w("Asks before running; pass --%s without a terminal (else exit 10).\n\n", runnerFlag(commandspec.FlagYes))
		}
		if c.Paging != nil {
			w("Paged: --%s follows every page, --%s N stops after N items.\n\n", runnerFlag(commandspec.FlagAll), runnerFlag(commandspec.FlagLimit))
		}
		for _, ex := range c.Examples {
			w("```\n%s\n```\n\n", ex)
		}
	}

	fl := func(flag string) string {
		n, _, _ := FlagFor(set, flag)
		return "--" + n
	}
	w("## Output\n\n")
	w("- Piped (or %s): compact JSON of the answer; lists with %s are one JSON object per line.\n", fl(commandspec.FlagJSON), fl(commandspec.FlagAll))
	w("- %s FORMAT: json, table", fl(commandspec.FlagOutput))
	if commandspec.IsTrue(l.Output.YAML) {
		w(", yaml")
	}
	for _, f := range slices.Sorted(maps.Keys(l.Output.Formats)) {
		w(", %s", f)
	}
	w(".\n- %s EXPR filters the JSON answer; %s FIELDS replaces the selection.\n", fl(commandspec.FlagJQ), fl(commandspec.FlagSelect))
	w("- Secret fields are masked (%s) unless %s is given.\n\n", l.Secrets.Mask, fl(commandspec.FlagShowSecrets))

	w("## Errors and exit codes\n\n")
	w("An error is one JSON line on stderr: {\"code\",\"message\",\"exit\",\"path\",\"requestId\"}.\n\n")
	for _, e := range ExitCodes(l) {
		w("- %s: %s\n", e[0], e[1])
	}
	return b.String()
}

func docSuffix(doc string) string {
	if doc == "" {
		return ""
	}
	return ": " + doc
}

// positionalDoc describes an argument taken by position.
func positionalDoc(a *commandspec.Arg) string {
	s := "`" + commandspec.EnvName(a.Name) + "` (position " + strconv.Itoa(a.Positional) + ") " + a.Kind
	if a.Needed() {
		s += ", required"
	}
	if len(a.Choices) > 0 {
		s += ", one of " + strings.Join(a.Choices, "|")
	}
	return s + docSuffix(a.Doc)
}

func argDoc(a *commandspec.Arg) string {
	flag := "--" + a.Flag
	if a.Secret {
		flag = "--" + a.Flag + "-stdin"
	}
	s := "`" + flag + "`"
	if a.Short != "" {
		s += " (-" + a.Short + ")"
	}
	kind := a.Kind
	if a.List {
		kind = "list of " + kind
	}
	if a.Bool != nil || a.Invert != nil {
		kind = commandspec.ArgBool
	}
	s += " " + kind
	if a.Needed() {
		s += ", required"
	}
	if len(a.Choices) > 0 {
		s += ", one of " + strings.Join(a.Choices, "|")
	}
	if a.Secret {
		s += ", secret: read from stdin"
	}
	if a.File {
		s += ", a file path or - for stdin"
	}
	return s + docSuffix(a.Doc)
}

// ExitCodes lists the base and app exit codes as [code, name] pairs.
func ExitCodes(l *commandspec.List) [][2]string {
	codes := slices.Sorted(maps.Keys(commandspec.ExitNames))
	var out [][2]string
	for _, c := range codes {
		out = append(out, [2]string{strconv.Itoa(c), commandspec.ExitNames[c]})
	}
	for _, c := range slices.Sorted(maps.Keys(l.Errors.Exits)) {
		out = append(out, [2]string{c, l.Errors.Exits[c]})
	}
	return out
}

// RunnerAdds reports whether the runner adds a translation flag to a
// command: --all and --limit on paged commands, --yes where it confirms,
// --show-secrets where the answer has secret fields, --select and
// --no-headers where the answer has fields (custom commands get all but
// --select), the rest everywhere; never one in the command's NoFlags.
func RunnerAdds(c *commandspec.Command, flag string) bool {
	if slices.Contains(c.NoFlags, flag) {
		return false
	}
	custom := c.Kind == commandspec.KindCustom
	fields := c.SelectPlaceholder != ""
	switch flag {
	case commandspec.FlagAll, commandspec.FlagLimit:
		return c.Paging != nil
	case commandspec.FlagYes:
		return c.Confirm != nil || custom
	case commandspec.FlagShowSecrets:
		return len(c.SecretPaths) > 0 || custom
	case commandspec.FlagSelect:
		return c.Field != "" && fields
	case commandspec.FlagNoHeaders:
		return custom || fields || (c.Output != nil && (c.Output.From != "" || len(c.Output.Columns) > 0))
	}
	return true
}

// TranslationFlags describes the flags the runner adds to generated
// commands, named as set gives them, as [flag, doc] pairs, each saying
// where it appears; the runner's describe uses the same list. On a command
// whose own API argument takes one of these names, the argument keeps it
// and the runner's flag is --cli-<name> there.
func TranslationFlags(set map[string]FlagName) [][2]string {
	docs := map[string]string{
		commandspec.FlagOutput:      "output format",
		commandspec.FlagJSON:        "compact JSON (same as -o json)",
		commandspec.FlagJQ:          "jq expression over the answer",
		commandspec.FlagSelect:      "GraphQL selection that replaces the default (commands whose answer has fields)",
		commandspec.FlagAll:         "follow every page (paged commands)",
		commandspec.FlagLimit:       "stop after N items (paged commands)",
		commandspec.FlagYes:         "answer yes to confirmations (commands that confirm)",
		commandspec.FlagDryRun:      "print the request, send nothing",
		commandspec.FlagShowSecrets: "print secret fields unmasked (commands with secret fields)",
		commandspec.FlagNoHeaders:   "tables without a header row (commands with tables)",
	}
	var out [][2]string
	for _, f := range commandspec.GlobalFlagValues {
		name, short, on := FlagFor(set, f)
		if !on {
			continue
		}
		shown := "--" + name
		if short != "" {
			shown = "-" + short + ", " + shown
		}
		out = append(out, [2]string{shown, docs[f]})
	}
	return out
}
