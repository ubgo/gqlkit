package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Llms writes the llms.txt page of an app: what it does, how to sign in
// without a terminal, global flags, values, every visible command with its
// flags and an example, output and error rules, and the exit codes. The
// runner prints the same page with `describe --llms`.
func Llms(l *commandspec.List) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	name := l.App.Name
	w("# %s\n\n", name)
	if l.App.Summary != "" {
		w("> %s\n\n", strings.TrimSuffix(l.App.Summary, ".")+".")
	}
	if len(l.Auth.Sources) > 0 {
		w("Sign in without a terminal: set %s, or pipe the token to `%s login --token-stdin`.\n", l.Auth.Env, name)
	}
	w("Every command prints JSON when piped; errors are one JSON line on stderr; exit codes are listed at the end.\n")
	w("Nothing ever prompts when stdin is not a terminal: pass --yes for commands that ask, and secrets through their --<flag>-stdin flag.\n\n")

	w("## Global flags\n\n")
	for _, f := range GlobalFlags(l) {
		w("- `%s`: %s\n", f[0], f[1])
	}
	w("\n")

	if len(l.Values) > 0 {
		w("## Values\n\nShared settings, filled from (first wins): flag, env var, project file, profile, default, lookup.\n\n")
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
			if e := commandspec.OrDefault(v.Env, ""); e != "" {
				src = append(src, e)
			}
			if v.ProjectFile != "" && l.ProjectFile.Name != "" {
				src = append(src, l.ProjectFile.Name+" "+v.ProjectFile)
			}
			if v.Profile != "" {
				src = append(src, "profile field "+v.Profile)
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
		if c.Confirm != nil {
			w("Asks before running; pass --yes without a terminal (else exit 10).\n\n")
		}
		if c.Paging != nil {
			w("Paged: --all follows every page, --limit N stops after N items.\n\n")
		}
		for _, ex := range c.Examples {
			w("```\n%s\n```\n\n", ex)
		}
	}

	w("## Output\n\n")
	w("- Piped (or --json): compact JSON of the answer; lists with --all are one JSON object per line.\n")
	w("- -o FORMAT: json, table")
	if commandspec.IsTrue(l.Output.YAML) {
		w(", yaml")
	}
	for _, f := range slices.Sorted(maps.Keys(l.Output.Formats)) {
		w(", %s", f)
	}
	w(".\n- --jq EXPR filters the JSON answer; --select FIELDS replaces the selection.\n")
	w("- Secret fields are masked (%s) unless --%s is given.\n\n", l.Secrets.Mask, l.Secrets.ShowFlag)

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
	if a.Required {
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
	if a.Required {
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

// GlobalFlags describes the global flags the app mounts, as [flag, doc]
// pairs; the runner's describe uses the same list.
func GlobalFlags(l *commandspec.List) [][2]string {
	docs := map[string]string{
		commandspec.FlagProfile:     "use a named profile",
		commandspec.FlagHost:        "server URL (also " + l.App.EnvPrefix + "_HOST)",
		commandspec.FlagTokenStdin:  "read the token from stdin (there is no --token flag)",
		commandspec.FlagOutput:      "output format",
		commandspec.FlagJSON:        "compact JSON (same as -o json)",
		commandspec.FlagJQ:          "jq expression over the answer",
		commandspec.FlagSelect:      "GraphQL selection that replaces the default",
		commandspec.FlagAll:         "follow every page",
		commandspec.FlagLimit:       "stop after N items",
		commandspec.FlagYes:         "answer yes to confirmations",
		commandspec.FlagDryRun:      "print the request, send nothing",
		commandspec.FlagShowSecrets: "print secret fields unmasked",
		commandspec.FlagTimeout:     "whole-request timeout",
		commandspec.FlagVerbose:     "log method, URL, status and timing to stderr",
		commandspec.FlagTrace:       "also log the document and variables (secrets redacted)",
		commandspec.FlagNoColor:     "no colour",
		commandspec.FlagNoInput:     "never prompt (also " + l.App.EnvPrefix + "_NO_INPUT=1)",
		commandspec.FlagNoHeaders:   "tables without a header row",
	}
	var out [][2]string
	for _, f := range commandspec.GlobalFlagValues {
		if !l.Flags.Global[f] {
			continue
		}
		if f == commandspec.FlagDryRun && !commandspec.IsTrue(l.Agents.DryRun) {
			continue
		}
		name := "--" + f
		if f == commandspec.FlagShowSecrets {
			name = "--" + l.Secrets.ShowFlag
		}
		if s := l.Flags.Short[f]; s != "" {
			name = "-" + s + ", " + name
		}
		out = append(out, [2]string{name, docs[f]})
	}
	return out
}
