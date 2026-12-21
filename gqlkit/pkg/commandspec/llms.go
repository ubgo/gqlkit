package commandspec

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Llms writes the llms.txt page of an app with the translation flags under
// their default names: what it does, the flags, values, every visible
// command with its flags and an example, output and error rules, and the
// exit codes. The runner prints the same page with `describe --llms`,
// with the flag names and clash prefix the app chose (LlmsWith).
func Llms(l *List) string { return LlmsWith(l, LlmsOptions{}) }

// LlmsOptions are the app's choices that change flag names in llms.txt:
// the runner's Options.Flags and Options.ClashPrefix.
type LlmsOptions struct {
	Flags map[string]FlagSetting
	// ClashPrefix is the clash prefix; "" means ClashPrefix.
	ClashPrefix string
}

// LlmsWith is Llms with the translation flags named as o gives them.
func LlmsWith(l *List, o LlmsOptions) string {
	set, prefix := o.Flags, o.ClashPrefix
	if prefix == "" {
		prefix = ClashPrefix
	}
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	name := l.App.Name
	w("# %s\n\n", name)
	if l.App.Summary != "" {
		w("> %s\n\n", strings.TrimSuffix(l.App.Summary, ".")+".")
	}
	w("Sign-in, the server address and the app's own flags are described by `%s --help`.\n", name)
	w("Every command prints JSON when piped; errors are one JSON line on stderr; exit codes are listed at the end.\n")
	yes, _, _ := FlagFor(set, FlagYes)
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
			if f := OrDefault(v.Flag, ""); f != "" {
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
				p := EnvName(a.Name)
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
			if val := l.Values[v]; val != nil && OrDefault(val.Flag, "") != "" {
				flags = append(flags, fmt.Sprintf("`--%s` value %s", *val.Flag, v))
			}
		}
		for _, f := range flags {
			w("- %s\n", f)
		}
		if len(flags) > 0 {
			w("\n")
		}
		// A translation flag whose name a flag of this command already
		// takes is <prefix><name> here (the runner's clash rule).
		own := OwnFlags(l, c)
		runnerFlag := func(flag string) string {
			n, _, _ := FlagFor(set, flag)
			if own[n] {
				return prefix + n
			}
			return n
		}
		var renamed []string
		for _, f := range GlobalFlagValues {
			n, _, on := FlagFor(set, f)
			switch {
			case !on || !own[n]:
			case RunnerAdds(l, c, f):
				renamed = append(renamed, fmt.Sprintf("`--%s` is the API's argument; the runner's is `--%s%s` here", n, prefix, n))
			default:
				renamed = append(renamed, fmt.Sprintf("`--%s` is the API's argument", n))
			}
		}
		if len(renamed) > 0 {
			w("%s.\n\n", strings.Join(renamed, "; "))
		}
		if c.Confirm != nil {
			w("Asks before running; pass --%s without a terminal (else exit 10).\n\n", runnerFlag(FlagYes))
		}
		if c.Paging != nil {
			w("Paged: --%s follows every page, --%s N stops after N items.\n\n", runnerFlag(FlagAll), runnerFlag(FlagLimit))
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
	w("- Piped (or %s): compact JSON of the answer; lists with %s are one JSON object per line.\n", fl(FlagJSON), fl(FlagAll))
	w("- %s FORMAT: json, table", fl(FlagOutput))
	if IsTrue(l.Output.YAML) {
		w(", yaml")
	}
	for _, f := range slices.Sorted(maps.Keys(l.Output.Formats)) {
		w(", %s", f)
	}
	w(".\n- %s EXPR filters the JSON answer; %s FIELDS replaces the selection.\n", fl(FlagJQ), fl(FlagSelect))
	w("- Secret fields are masked (%s) unless %s is given.\n\n", l.Secrets.Mask, fl(FlagShowSecrets))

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
func positionalDoc(a *Arg) string {
	s := "`" + EnvName(a.Name) + "` (position " + strconv.Itoa(a.Positional) + ") " + a.Kind
	if a.Needed() {
		s += ", required"
	}
	if len(a.Choices) > 0 {
		s += ", one of " + strings.Join(a.Choices, "|")
	}
	return s + docSuffix(a.Doc)
}

func argDoc(a *Arg) string {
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
		kind = ArgBool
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
