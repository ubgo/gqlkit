package commandgen

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// llms is the page llms.txt: what an agent needs to run the program.
func (a *about) llms() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	runner := a.runner
	p("# %s\n", a.App)
	if a.Summary != "" {
		p("> %s\n", a.Summary)
	}
	p("Sign-in, the server address and the app's own flags are described by `%s --help`; this page cannot know them.", a.App)
	p("Every command below prints JSON when piped; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.")
	pass := "secrets through their --<flag>-stdin switch"
	if yes, on := runner[commandspec.FlagYes]; on {
		pass = "--" + yes.Flag + " for commands that ask and " + pass
	}
	p("Nothing prompts without a terminal or with JSON output: pass %s.\n", pass)
	p("## Runner flags\n\nEach command's section names the ones it takes.\n")
	for _, f := range a.Flags {
		p("- `%s`: %s", f.Flag, f.Doc)
	}
	p("")
	if len(a.Groups) > 0 {
		p("## Groups\n")
		for _, g := range a.Groups {
			also, runs := "", ""
			if len(g.Aliases) > 0 {
				also = " (also `" + strings.Join(g.Aliases, "`, `") + "`)"
			}
			if g.Runs != "" {
				runs = fmt.Sprintf("; alone it runs `%s %s`", a.App, g.Runs)
			}
			p("- `%s %s`%s: %s%s", a.App, g.Name, also, commandspec.LineText(g.Summary), runs)
		}
		p("")
	}
	p("## Commands\n")
	for _, c := range a.Commands {
		if !c.Hidden {
			c.llms(p, runner)
		}
	}
	if a.raw {
		p("%s", fmt.Sprintf(llmsRaw, a.App))
	}
	a.llmsOutput(p, runner)
	p("## Errors and exit codes\n\nAn error is one JSON line on stderr: {\"code\",\"message\",\"exit\",\"path\",\"requestId\"}. `code` is the server's error code when it gave one, else a name below.\n")
	for _, code := range a.ExitCodes.keys {
		also := ""
		if codes := a.SubCodes.values[code]; len(codes) > 0 {
			also = " (also " + strings.Join(codes, ", ") + ")"
		}
		p("- %s: %s%s", code, a.ExitCodes.values[code], also)
	}
	return b.String()
}

const llmsRaw = "### `%s api graphql`\n" + `
Send a GraphQL document; prints the data object

Any document goes through the app's sign-in and error mapping. It asks nothing: a mutation runs unconfirmed.

- ` + "`--query`" + ` the document
- ` + "`--file`" + ` a file with the document, or - for stdin
- ` + "`--var`" + ` NAME=VALUE (repeat it): text for a String or ID variable, else JSON when it is some, else text; never a secret
- ` + "`--var-stdin`" + ` NAME: that variable's value is read from stdin
`

// llmsOutput says how answers print.
func (a *about) llmsOutput(p func(string, ...any), runner map[string]aboutRunner) {
	flag := func(key string) string { return "--" + runner[key].Flag }
	on := func(key string) bool { return runner[key].Flag != "" }
	p("## Output\n")
	if on(commandspec.FlagJSON) {
		p("- Piped, or with %s: compact JSON of the answer.", flag(commandspec.FlagJSON))
	} else {
		p("- Piped: compact JSON of the answer.")
	}
	var say []string
	if on(commandspec.FlagJQ) {
		say = append(say, fmt.Sprintf("%s EXPR runs once over the answer (with --%s or --%s over the list of items), before the format",
			flag(commandspec.FlagJQ), orKey(runner, commandspec.FlagAll), orKey(runner, commandspec.FlagLimit)))
	}
	if on(commandspec.FlagSelect) {
		say = append(say, flag(commandspec.FlagSelect)+" FIELDS replaces the fields asked for, of the items where the command is paged")
	}
	if len(say) > 0 {
		p("- %s.", strings.Join(say, "; "))
	}
	most := 0
	for _, c := range a.Commands {
		if c.Paging != nil {
			most = c.Paging.MaxItems
		}
	}
	if most > 0 {
		all, limit := orKey(runner, commandspec.FlagAll), orKey(runner, commandspec.FlagLimit)
		p("- With --%s or --%s N a paged command prints its items: in a pipe one JSON item per line, on a terminal or with --%s one list. A run without --%s stops at %d items; when more follow it is exit 11, paging_capped.",
			all, limit, orKey(runner, commandspec.FlagJQ), limit, most)
	}
	p("")
}

// llms writes the section of one command.
func (c *aboutCommand) llms(p func(string, ...any), runner map[string]aboutRunner) {
	p("### `%s`\n", c.usage)
	if !commandspec.StartsWithSentence(c.Doc, c.Summary) && c.Summary != "" {
		p("%s\n", blockText(c.Summary))
	}
	if c.Doc != "" {
		p("%s\n", blockText(c.Doc))
	}
	c.llmsInput(p)
	if c.Paging != nil {
		p("Paged: --%s follows every page, --%s N gives the first N items. Without them the output is the one page the server sent.\n",
			orKey(runner, commandspec.FlagAll), orKey(runner, commandspec.FlagLimit))
	}
	if c.Confirm != nil {
		asks := "Asks"
		if c.Confirm.Asks != "always" {
			asks = "May ask"
		}
		p("%s before it runs; pass --%s without a terminal (else exit 10).\n", asks, orKey(runner, commandspec.FlagYes))
	}
	if o := c.Output; o != nil {
		text := "Formats: " + strings.Join(o.Formats, ", ")
		if o.Default != "" {
			text += "; " + o.Default + " without a flag"
		}
		if o.FormatFlag != "" {
			text += "; also --" + o.FormatFlag
		}
		p("%s.\n", text)
	}
	if len(c.RunnerFlags) > 0 {
		var names []string
		for _, f := range c.RunnerFlags {
			names = append(names, "`--"+f.Flag+"`")
		}
		p("Runner flags: %s.\n", strings.Join(names, ", "))
	}
	if len(c.Examples) > 0 {
		p("%s\n", fencedText(strings.Join(c.Examples, "\n")))
	}
}

// llmsInput lists what a command takes.
func (c *aboutCommand) llmsInput(p func(string, ...any)) {
	lines := 0
	for _, w := range c.words {
		kind, doc := "", w.doc
		if w.kind != "" {
			kind = " " + w.kind
		}
		if w.list {
			kind += ", a list"
		}
		if doc != "" {
			doc = ": " + doc
		}
		p("- `%s` word%s%s", w.word, kind, doc)
		lines++
	}
	for _, f := range c.Flags {
		if !f.runner {
			p("- %s", f.line())
			lines++
		}
	}
	if c.Custom != nil && c.Custom.Passthrough {
		p("- `-- COMMAND...` the program to run")
		lines++
	}
	if lines > 0 {
		p("")
	}
}

func orKey(runner map[string]aboutRunner, key string) string {
	if f := runner[key]; f.Flag != "" {
		return f.Flag
	}
	return key
}

// line is a flag in a list: "`-n, --name` string, required: its doc".
func (f *aboutFlag) line() string {
	name := "`" + commandspec.ShowFlag(f.Flag, f.Short) + "`"
	if f.word != "" {
		name = "`" + f.word + "` or " + name
	}
	text := name + " " + cmp.Or(f.ValueKind, f.Kind)
	if f.ListForm != "" {
		text += ", a list"
	}
	if (f.Required || f.Asked) && f.word == "" {
		text += ", required"
	}
	if f.Asked {
		text += ", read from stdin, a terminal asks for it"
	} else if f.ValueKind != "" {
		text += ", read from stdin"
	}
	if f.Doc != "" {
		text += ": " + f.Doc
	}
	return text
}

// marked is a line Markdown may read as more than text: a heading, a list
// item, a fence, HTML. A text of the schema with one is quoted whole, so that
// nothing in it ends or starts anything on the page.
var marked = regexp.MustCompile("^ {0,3}(?:[#>|<\\[:=]|[-+*_]|\\d{1,9}[.)](?:\\s|$)|```|~~~)|^ *\t|^ {4}")

// blockText is a text on lines of its own.
func blockText(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	plain := true
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
		plain = plain && !marked.MatchString(lines[i])
	}
	if plain {
		return strings.Join(lines, "\n")
	}
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n")
}

// fencedText is a text in a code fence longer than any in it.
func fencedText(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + text + "\n" + fence
}
