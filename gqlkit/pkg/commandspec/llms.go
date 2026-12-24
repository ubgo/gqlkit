package commandspec

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// LlmsFlagsHeading heads llms.txt's list of the runner's translation
// flags, and LlmsScopedFlagsLine starts the line of a command's section
// that names the flags with a scope it takes (--select, --show-secrets,
// --no-headers, --yes), beside those every command takes.
const (
	LlmsFlagsHeading    = "Runner flags"
	LlmsScopedFlagsLine = "Scoped runner flags here:"
)

// Llms writes the llms.txt page of an app with the translation flags under
// their default names: what it does, the flags, values, every visible
// command with its flags and an example, output and error rules, and the
// exit codes. The runner prints the same page with `describe --llms`,
// with the flag names and clash prefix the app chose (LlmsWith). The page
// is also the instructions of an agent skill for the app: a SKILL.md is
// front matter (name, description) followed by it (docs/commands/agents.md,
// "Ship it as an agent skill").
func Llms(l *List) string { return LlmsWith(l, LlmsOptions{}) }

// LlmsOptions are the app's choices that change flag names in llms.txt:
// the runner's Options.Flags and Options.ClashPrefix.
type LlmsOptions struct {
	Flags map[string]FlagSetting
	// ClashPrefix is the clash prefix; "" means ClashPrefix.
	ClashPrefix string
	// Gaps are, by a translation flag's key, the commands of the mounted
	// app that take it otherwise than the flags section shows it (the
	// runner fills them from its command tree); each is listed under the
	// flag.
	Gaps map[string][]FlagGap
	// BuildTime marks the page the generator writes before any app mounts
	// the list: Gaps then come from ListFlagGaps, which knows the list's
	// commands and the runner's built-ins but not the commands the app
	// adds itself (nor cobra's help and completion). Under a flag set
	// Everywhere the page says so and points to `describe --llms`, which
	// reads the mounted app.
	BuildTime bool
	// MaskAll is the app's mask mode for this run (the runner's
	// Options.MaskSecrets): secret fields are masked whatever
	// --show-secrets says, and the page says so. The generator cannot know
	// it (the mode is decided per run), so its page leaves it out.
	MaskAll bool
}

// LlmsWith is Llms with the translation flags named as o gives them.
func LlmsWith(l *List, o LlmsOptions) string {
	l = withoutNil(l)
	if o.ClashPrefix == "" {
		o.ClashPrefix = ClashPrefix
	}
	p := &llmsPage{l: l, o: o, shared: l.sharedWords()}
	p.intro()
	p.flags()
	p.values()
	p.groups()
	p.w("## Commands\n\n")
	for _, c := range l.Commands {
		if !c.Hidden {
			p.command(c)
		}
	}
	if IsTrue(l.Agents.RawAPI) {
		p.command(APIGraphQL())
	}
	p.output()
	p.errors()
	return p.b.String()
}

// llmsPage writes llms.txt, one method per section.
type llmsPage struct {
	l *List
	o LlmsOptions
	b strings.Builder
	// shared is what each value's flag takes where it takes the same on every
	// command (sharedWords).
	shared map[string]string
}

func (p *llmsPage) w(format string, args ...any) { fmt.Fprintf(&p.b, format, args...) }

// flag is a translation flag as the app mounts it ("--output"); on is false
// when the app turned it off, and then the page does not speak of it.
func (p *llmsPage) flag(flag string) (shown string, on bool) {
	name, _, on := FlagFor(p.o.Flags, flag)
	return "--" + name, on
}

func (p *llmsPage) intro() {
	name := p.l.App.Name
	p.w("# %s\n\n", name)
	if s := lineText(p.l.App.Summary); s != "" {
		if !endsSentence(s) {
			s += "."
		}
		p.w("> %s\n\n", s)
	}
	p.w(llmsSignIn+"`%s --help`.\n", name)
	own := ""
	for _, c := range p.l.Commands {
		if !c.Hidden && c.Output != nil && c.Output.Default != "" {
			own = ", but where a command's section names its own"
			break
		}
	}
	p.w("Every command below prints %s when piped%s; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.\n", p.pipeFormat(), own)
	var pass []string
	yes, yesOn := p.flag(FlagYes)
	if yesOn {
		switch {
		case !Everywhere(p.o.Flags, FlagYes):
			pass = append(pass, yes+" for commands that ask")
		case len(p.o.Gaps[FlagYes]) > 0:
			pass = append(pass, yes+" (every command takes it but those listed under it below; it does nothing where nothing asks)")
		default:
			pass = append(pass, yes+" (every command takes it; it does nothing where nothing asks)")
		}
	}
	if confirm, on := p.flag(FlagConfirm); on && HasMatch(p.l) {
		typed := confirm + " VALUE for those that ask for a value typed back"
		if yesOn {
			typed += " (" + yes + " does not skip that)"
		}
		pass = append(pass, typed)
	}
	pass = append(pass, "secrets through their --<flag>-stdin switch")
	p.w("The commands below never prompt without a terminal or with JSON output: pass %s.\n\n", joinAnd(pass))
}

func (p *llmsPage) flags() {
	p.w("## %s\n\n", LlmsFlagsHeading)
	others := "The app's own commands take"
	if IsTrue(p.l.Agents.Describe) {
		others = "`" + p.l.App.Name + " describe` and the app's own commands take"
	}
	p.w("Every command under Commands takes each flag below where its note says (no note: all of them), under the name shown, but the commands listed under it; each command's section names the scoped ones it takes. %s none of them, but a flag whose note says every command.\n\n", others)
	for _, f := range ListTranslationFlags(p.l, p.o.Flags) {
		p.w("- `%s`: %s\n", f.Flag, f.Doc)
		for _, g := range p.o.Gaps[f.Key] {
			if g.Flag == "" {
				p.w("  - not on `%s`\n", g.Command)
			} else {
				p.w("  - `%s` takes it as `%s`\n", g.Command, g.Flag)
			}
		}
		if p.o.BuildTime && Everywhere(p.o.Flags, f.Key) {
			if IsTrue(p.l.Agents.Describe) {
				p.w("  - the app's own commands are not known when this page is generated: `%s describe --llms` names any that take it otherwise\n", p.l.App.Name)
			} else {
				p.w("  - the app's own commands are not known when this page is generated: any of them may take it otherwise\n")
			}
		}
	}
	p.w("\n")
}

func (p *llmsPage) values() {
	if len(p.l.Values) == 0 {
		return
	}
	p.w("## Values\n\nShared settings, filled from (first wins): flag, the app's own settings, default, lookup. What a flag takes, where it is more than plain text, is said here, or by a command where that differs.\n\n")
	for _, n := range slices.Sorted(maps.Keys(p.l.Values)) {
		takes := ""
		if p.shared[n] != "" {
			takes = "; takes " + p.shared[n]
		}
		p.w("- `%s`%s%s%s\n", n, docSuffix(lineText(p.l.Values[n].Doc)), valueSources(p.l.Values[n]), takes)
	}
	p.w("\n")
}

// groups lists the groups of the commands: "- `app var` (also `vars`):
// Read and set variables".
func (p *llmsPage) groups() {
	paths := p.l.GroupPaths()
	if len(paths) == 0 {
		return
	}
	p.w("## Groups\n\n")
	for _, g := range paths {
		also := ""
		if a := p.l.Groups[g]; len(a) > 0 {
			also = " (also `" + strings.Join(a, "`, `") + "`)"
		}
		p.w("- `%s %s`%s: %s\n", p.l.App.Name, g, also, lineText(p.l.GroupSummary(g)))
	}
	p.w("\n")
}

func (p *llmsPage) command(c *Command) {
	p.w("### `%s`\n\n", Usage(p.l.App.Name+" "+c.Name, c))
	if c.Summary != "" && !startsWithSentence(c.Doc, c.Summary) {
		p.w("%s\n\n", blockText(lineText(c.Summary)))
	}
	if c.Doc != "" {
		p.w("%s\n\n", blockText(c.Doc))
	}
	m := MountFlags(MountInput{List: p.l, Command: c, Flags: p.o.Flags, ClashPrefix: p.o.ClashPrefix})
	flags := p.commandFlags(c, m)
	for _, f := range flags {
		p.w("- %s\n", f)
	}
	if len(flags) > 0 {
		p.w("\n")
	}
	p.runnerFlags(c, m)
	p.commandOutput(c)
	for _, ex := range c.Examples {
		p.w("%s\n\n", fencedText(ex))
	}
}

// commandFlags describes a command's own input: its arguments, custom
// flags and values; m is the command's translation flags.
func (p *llmsPage) commandFlags(c *Command, m FlagMount) []string {
	var out []string
	enums, facts := JSONEnumNotes(p.l, c), FactsOf(p.l, c)
	for _, a := range c.Args {
		if a.Positional > 0 || a.Flag != "" && !a.HiddenFlag {
			out = append(out, argDoc(facts, a, enums[a]))
		}
		if f, on := m.Get(a.Global); a.Global == FlagLimit && on {
			// The runner's --limit is this argument: described like describe.
			out = append(out, fmt.Sprintf("`--%s` %s, %s", f.Name, a.Kind, pageSizeNote(facts, a)+itemText(a.Doc)))
		}
	}
	if f, ok := CommandFormatFlag(p.l, c); ok {
		out = append(out, fmt.Sprintf("`--%s`%s %s", f.Name, shortSuffix(f.Short), f.Doc()))
	}
	if c.Custom != nil {
		// An added command's words, as the usage line names them (Usage).
		for i, w := range c.Custom.Positional {
			out = append(out, fmt.Sprintf("`%s` (position %d)", EnvName(w), i+1))
		}
		switch {
		case c.Custom.Passthrough:
			out = append(out, "`-- ARGS...` (any more words, passed on as given)")
		case c.Custom.MoreArgs:
			out = append(out, "`ARGS...` (any more words)")
		}
		for _, name := range slices.Sorted(maps.Keys(c.Custom.Flags)) {
			d := c.Custom.Flags[name]
			notes := strings.Join(append([]string{d.Type}, CustomFlagNotes(p.l, c, name)...), ", ")
			out = append(out, fmt.Sprintf("`--%s`%s (%s)%s", name, shortSuffix(d.Short), notes, itemText(d.Doc)))
		}
	}
	for _, v := range c.Values {
		if val := p.l.Values[v]; val != nil && OrDefault(val.Flag, "") != "" {
			notes := []string{"value " + v}
			if words := valueWords(facts, v); words != p.shared[v] {
				notes = appendNotes(notes, words)
			}
			notes = append(notes, leftOutNotes(facts, val, v)...)
			for _, a := range facts.FilledBy(v) {
				if a.Flag == "" && a.Positional == 0 {
					notes = append(notes, enums[a]...)
				}
			}
			out = append(out, fmt.Sprintf("`--%s` %s", *val.Flag, strings.Join(notes, ", ")))
		}
	}
	return out
}

// renamedFlags names the translation flags that give way to a flag of the
// command's own.
func (p *llmsPage) renamedFlags(m FlagMount) {
	var renamed []string
	for _, f := range m.Flags {
		if !f.OwnName {
			continue
		}
		line := fmt.Sprintf("`--%s` is %s", f.AppName, ownerWords(f.NameOwner))
		if f.Mounted {
			line += fmt.Sprintf("; the runner's is `--%s`%s here", f.Name, shortSuffix(f.Short))
		}
		renamed = append(renamed, line)
	}
	if len(renamed) > 0 {
		p.w("%s.\n\n", strings.Join(renamed, "; "))
	}
}

// runnerFlags says which translation flags a command has under another name
// (one of its own flags has the plain name: the runner's clash rule), and
// how to confirm and page it; m is the command's translation flags.
func (p *llmsPage) runnerFlags(c *Command, m FlagMount) {
	// here is the flag's name on this command, "" when it has none.
	here := func(flag string) string {
		if f, ok := m.Get(flag); ok {
			return "--" + f.Name
		}
		return ""
	}
	p.renamedFlags(m)
	asks, silent := "Asks before running", ""
	if c.Confirm != nil && c.Confirm.Condition() != "" {
		asks, silent = "May ask before running ("+conditionText(c.Confirm)+")", " When it does not ask, it runs at once."
		if dry := here(FlagDryRun); dry != "" {
			silent += " " + dry + " shows the question, if it asks, and sends nothing."
			if conditionLooksUp(c) {
				silent += " With `asks` in its `confirmUnsure`, only the run knows whether it asks."
			}
		}
	}
	if a := c.MatchArg(); a != nil {
		line := asks + ": type the value of " + MatchLabel(a) + " back to confirm; without a terminal "
		if cf := here(FlagConfirm); cf != "" {
			line += "pass " + cf + " with that value (else exit 10)."
			silent = strings.Replace(silent, ", it runs at once", ", it runs at once unless "+cf+" has another value (exit 10)", 1)
		} else {
			line += "it ends with exit 10."
		}
		if OpenMatch(FactsOf(p.l, c)) != nil {
			line += " It may be left out: a run that asks without it is exit 2."
		}
		if yes := here(FlagYes); yes != "" {
			line += " " + yes + " does not skip it."
		}
		p.w("%s%s\n\n", line, silent)
	} else if c.Confirm != nil {
		if yes := here(FlagYes); yes != "" {
			p.w("%s; pass %s without a terminal (else exit 10).%s\n\n", asks, yes, silent)
		} else {
			p.w("%s; without a terminal it ends with exit 10.%s\n\n", asks, silent)
		}
	}
	var paged []string
	if all := here(FlagAll); all != "" {
		paged = append(paged, all+" follows every page")
	}
	if limit := here(FlagLimit); limit != "" && c.PageSizeArg() != nil {
		paged = append(paged, limit+" N is the page size and gives the first N items")
	} else if limit != "" {
		paged = append(paged, limit+" N gives the first N items, following the pages")
	}
	if len(paged) > 0 {
		p.w("Paged: %s.\n\n", strings.Join(paged, ", "))
	}
	p.scopedFlags(c, here)
}

// scopedFlags lists the runner flags whose scope line cannot say whether
// this command takes them (here names each as mounted on it, "" when it
// has none). A flag set Everywhere is on every command (its gaps are
// listed under it); a confirmation's line already names --yes.
func (p *llmsPage) scopedFlags(c *Command, here func(flag string) string) {
	var takes []string
	for _, f := range []string{FlagSelect, FlagYes, FlagShowSecrets, FlagNoHeaders} {
		if Everywhere(p.o.Flags, f) || f == FlagYes && c.Confirm != nil {
			continue
		}
		if n := here(f); n != "" {
			takes = append(takes, "`"+n+"`")
		}
	}
	if len(takes) > 0 {
		p.w("%s %s.\n\n", LlmsScopedFlagsLine, strings.Join(takes, ", "))
	}
}

func (p *llmsPage) output() {
	p.w("## Output\n\n")
	jsonFlag, jsonOn := p.flag(FlagJSON)
	line := "- Piped"
	if p.pipeIsJSON() {
		line = p.pipedJSON(jsonFlag, jsonOn)
	} else {
		line += ": " + p.pipeFormat()
		if jsonOn {
			line += "; " + jsonFlag + ": compact JSON of the answer"
		}
	}
	p.w("%s.\n%s", line, p.rootField())
	if f, on := p.flag(FlagOutput); on {
		formats := []string{FormatJSON, FormatTable}
		if IsTrue(p.l.Output.YAML) {
			formats = append(formats, FormatYAML)
		}
		formats = append(formats, slices.Sorted(maps.Keys(p.l.Output.Formats))...)
		p.w("- %s FORMAT: %s.\n", f, strings.Join(formats, ", "))
	}
	var filters []string
	if f, on := p.flag(FlagJQ); on {
		jq := f + " EXPR runs once over the answer"
		if all, on := p.flag(FlagAll); on {
			with := all
			if limit, on := p.flag(FlagLimit); on {
				with += " or " + limit
			}
			jq += " (with " + with + ", the list of the items)"
		}
		filters = append(filters, jq+", on a terminal and in a pipe alike, before the format prints its results")
	}
	if f, on := p.flag(FlagSelect); on {
		filters = append(filters, f+" FIELDS replaces the selection")
	}
	if len(filters) > 0 {
		p.w("- %s.\n", strings.Join(filters, "; "))
	}
	p.pagedOutput()
	if !HasSecretFields(p.l) {
		p.w("\n")
		return
	}
	line = "- Secret fields are masked (" + p.l.Secrets.Mask + ")"
	f, on := p.flag(FlagShowSecrets)
	switch {
	case p.o.MaskAll:
		line += "; the app's mask mode is on for this run, so they stay masked"
		if on {
			line += " even with " + f
		}
	case on:
		line += " unless " + f + " is given"
	}
	p.w("%s.\n\n", line)
}

// pagedOutput says what a paged command prints with and without --all and
// --limit, where those items are one per line and where one array (the
// output stage's streams), and names the list's MaxItems stop, so a count
// of that many items reads as "at least".
func (p *llmsPage) pagedOutput() {
	if !slices.ContainsFunc(p.l.Commands, func(c *Command) bool { return c.Paging != nil }) {
		return
	}
	all, allOn := p.flag(FlagAll)
	limit, limitOn := p.flag(FlagLimit)
	var with []string
	if allOn {
		with = append(with, all)
	}
	if limitOn {
		with = append(with, limit+" N")
	}
	line := "- A paged command prints the one page the server sent (in JSON and YAML, the page object)"
	if len(with) > 0 {
		line += "; with " + strings.Join(with, " or ") + ", the items" + p.itemsInJSON()
	}
	most := strconv.Itoa(p.l.Paging.MaxItems)
	line += ". A run reads at most " + most + " items: when more follow, it ends with exit 11 (" + CodePagingCapped + ") after printing them, so " + most + " items mean at least " + most
	if limitOn {
		line += "; " + limit + " N above " + most + " reads N"
	}
	p.w("%s.\n", line)
}

// itemsInJSON says when the JSON items of a paged run are one per line
// and when one array: ": in a pipe one JSON item per line (NDJSON), ...".
func (p *llmsPage) itemsInJSON() string {
	jsonFlag, jsonOn := p.flag(FlagJSON)
	if !p.pipeIsJSON() && !jsonOn {
		return ""
	}
	if !IsTrue(p.l.Output.ListStream) {
		return ", in JSON one array"
	}
	pipe := "in a pipe"
	switch {
	case !p.pipeIsJSON():
		pipe += " with " + jsonFlag
	case jsonOn:
		pipe += ", with or without " + jsonFlag
	}
	array := "on a terminal"
	if jq, on := p.flag(FlagJQ); on {
		array += ", or with " + jq + ","
	}
	return ": " + pipe + ", one JSON item per line (NDJSON); " + array + " JSON is one array"
}

// pipeIsJSON reports whether a piped run prints JSON (List.Output.Default.Pipe).
func (p *llmsPage) pipeIsJSON() bool {
	f, ok := FormatDef(p.l, nil, p.pipeName())
	return ok && f.Kind == FormatJSON
}

// pipeName is the format of a piped run that names none.
func (p *llmsPage) pipeName() string {
	if p.l.Output.Default.Pipe == "" {
		return FormatJSON
	}
	return p.l.Output.Default.Pipe
}

// pipeFormat names the format of a piped run: "JSON", or "the `yaml`
// format".
func (p *llmsPage) pipeFormat() string {
	if name := p.pipeName(); name != FormatJSON || !p.pipeIsJSON() {
		return "the `" + name + "` format"
	}
	return "JSON"
}

// commandOutput says how a command prints when it differs from the app:
// secret fields shown on purpose (Secrets: SecretsShow, unless the app's
// mask mode is on), its own formats, its own default (which a pipe uses
// too).
func (p *llmsPage) commandOutput(c *Command) {
	if c.Secrets == SecretsShow && !p.o.MaskAll && HasSecretFields(p.l) {
		p.w("Prints secret fields unmasked: printing them is what it is for.\n\n")
	}
	if c.Output == nil {
		return
	}
	var parts []string
	if names := slices.Sorted(slices.Values(FormatNames(p.l, c))); !slices.Equal(names, FormatNames(p.l, nil)) {
		parts = append(parts, "Formats: `"+strings.Join(names, "`, `")+"`")
	}
	if c.Output.Default != "" {
		parts = append(parts, "default `"+c.Output.Default+"`, piped too")
	}
	if len(parts) > 0 {
		p.w("%s.\n\n", strings.Join(parts, "; "))
	}
}

func (p *llmsPage) errors() {
	p.w("## Errors and exit codes\n\n")
	p.w("An error is one JSON line on stderr: {\"code\",\"message\",\"exit\",\"path\",\"requestId\"}. `code` is the server's error code when it gave one (exit 11 too), else a name below.\n\n")
	for _, e := range ExitCodes(p.l) {
		n, _ := strconv.Atoi(e[0])
		if sub := ExitSubCodes[n]; len(sub) > 0 {
			p.w("- %s: %s (also %s)\n", e[0], e[1], strings.Join(sub, ", "))
			continue
		}
		p.w("- %s: %s\n", e[0], e[1])
	}
}

// joinAnd joins items as a sentence does: "a, b, and c" ("a and b").
func joinAnd(items []string) string {
	if len(items) < 3 {
		return strings.Join(items, " and ")
	}
	return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
}

func docSuffix(doc string) string {
	if doc == "" {
		return ""
	}
	return ": " + doc
}

func shortSuffix(short string) string {
	if short == "" {
		return ""
	}
	return " (-" + short + ")"
}

// argDoc describes one argument: how it is given, its kind and its notes,
// those on the enums inside its JSON (JSONEnumNotes) last.
func argDoc(c *CommandFacts, a *Arg, enums []string) string {
	var s string
	switch {
	case a.Positional > 0 && a.Flag != "":
		s = "`" + EnvName(a.Name) + "` (position " + strconv.Itoa(a.Positional) + ", or `--" + a.Flag + "`" + shortSuffix(a.Short) + ")"
	case a.Positional > 0:
		s = "`" + EnvName(a.Name) + "` (position " + strconv.Itoa(a.Positional) + ")"
	case a.Secret:
		s = "`--" + a.Flag + "-stdin`" + shortSuffix(a.Short)
	default:
		s = "`--" + a.Flag + "`" + shortSuffix(a.Short)
	}
	notes := ArgNotes(c, a)
	if kind := kindWord(a); kind != "" && !a.Secret { // a secret's note on stdin says it
		notes = append([]string{kind}, notes...)
	}
	if a.Secret {
		notes = append(notes, "secret")
	}
	notes = append(notes, enums...)
	return s + " " + strings.Join(notes, ", ") + itemText(a.Doc)
}

// startsWithSentence reports whether doc starts with the sentence s (the
// generator's summary is the doc's first sentence), its line breaks read as
// blanks: "List widgets" starts "List widgets. Newest first." but not "List
// widgets of a project.".
func startsWithSentence(doc, s string) bool {
	doc = strings.Join(strings.Fields(doc), " ")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || !strings.HasPrefix(doc, s) {
		return false
	}
	return len(doc) == len(s) || endsSentence(s) || doc[len(s)] == '.'
}
