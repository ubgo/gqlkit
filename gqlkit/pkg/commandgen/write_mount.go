package commandgen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// group writes the function of a group: a command that holds others, and runs
// its list alone where it has one.
func (p *plan) group(f *goFile, path string) {
	g := p.g
	word := path[strings.LastIndex(path, " ")+1:]
	summary, aliases := g.list.GroupSummary(path), g.list.Groups[path]
	fn := p.groups[path]
	typed := strings.TrimSpace(p.app + " " + path)
	if list := g.runs(path); list != nil {
		f.p("// %s is `%s`, which runs `%s`.", fn, typed, p.typed(list))
		f.p("func %s(app *commands.App, code Code) *cobra.Command {", fn)
		f.p("group := %s(app, code)", p.funcs[list])
		if len(aliases)+len(list.Aliases) > 0 {
			f.p("group.Use, group.Short, group.Aliases = %q, %q, %s", word, summary, stringSlice(aliases))
		} else {
			f.p("group.Use, group.Short = %q, %q", word, summary)
		}
		f.p("group.Long = %q", strings.TrimSpace(summary+"\n\nAlone it runs `"+p.typed(list)+"`."))
	} else {
		f.p("// %s is `%s`.", fn, typed)
		f.p("func %s(app *commands.App, code Code) *cobra.Command {", fn)
		more := ""
		if len(aliases) > 0 {
			more = ", " + quotedList(aliases)
		}
		f.p("group := app.Group(%q, %q%s)", word, summary, more)
	}
	if hidden := !slices.Contains(g.list.GroupPaths(), path); hidden {
		f.p("group.Hidden = true")
	}
	f.p("group.AddCommand(")
	for _, call := range p.children(path) {
		f.p("%s(app, code),", call)
	}
	f.p(")\nreturn group\n}\n")
}

func stringSlice(names []string) string {
	if len(names) == 0 {
		return "nil"
	}
	return "[]string{" + quotedList(names) + "}"
}

// children are the functions of the commands and groups right under a group,
// "" for the root, by name.
func (p *plan) children(path string) []string {
	calls := map[string]string{}
	for _, c := range p.g.list.Commands {
		if commandspec.ParentPath(c.Name) == path {
			calls[c.Name] = p.funcs[c]
		}
	}
	for group, fn := range p.groups {
		if commandspec.ParentPath(group) == path {
			calls[group] = fn
		}
	}
	var out []string
	for _, name := range sortedKeys(calls) {
		out = append(out, calls[name])
	}
	return out
}

// mountFile writes Code, the settings, Mount and the exit codes.
func (p *plan) mountFile() *goFile {
	l := p.g.list
	f := newGoFile(p.m.Package)
	what := "generated commands"
	if p.app != "" {
		what = "commands of " + p.app
	}
	f.doc = comment(fmt.Sprintf("Package %s holds the %s.", p.m.Package, what)) + "\n"
	f.p("// Code is the app's own Go that the commands call. Mount refuses a nil one.")
	f.p("type Code struct {")
	for _, x := range p.code {
		f.p("// %s %s", x.name, x.doc())
		f.p("%s %s", x.name, x.goType)
		f.use(x.goType)
		if strings.Contains(x.goType, "io.Writer") {
			f.std["io"] = true
		}
	}
	f.p("}\n")
	describes, llms := commandspec.On(l.Agents.Describe), commandspec.On(l.Agents.LlmsTxt)
	if describes {
		f.std["embed"] = true
		f.p("//go:embed %s\nvar describe []byte\n", describeFile)
		if llms {
			f.p("//go:embed %s\nvar llms []byte\n", llmsFile)
		}
	}
	p.settings(f, describes, describes && llms)
	p.mount(f)
	p.exitFor(f)
	return f
}

// settings writes the constants of the list.
func (p *plan) settings(f *goFile, describes, llms bool) {
	g, l := p.g, p.g.list
	f.p("// settings are the constants of the list.")
	f.p("var settings = commands.Settings{")
	f.p("Name: %q,", p.app)
	f.p("ExitFor: exitFor,")
	if len(l.Errors.Exits) > 0 {
		var items []string
		for _, code := range sortedKeys(l.Errors.Exits) {
			n, _ := strconv.Atoi(code)
			items = append(items, fmt.Sprintf("%d: %q", n, l.Errors.Exits[code]))
		}
		f.p("ExitNames: map[int]string{%s},", strings.Join(items, ", "))
	}
	f.p("Mask: %q,", l.Secrets.Mask)
	p.flagNames(f)
	if names := g.secretNames(); len(names) > 0 {
		f.p("Secrets: map[string]string{")
		for _, name := range sortedKeys(names) {
			f.p("%q: %q,", name, names[name])
		}
		f.p("},")
		p.publicNames(f, names)
	}
	if inputs := g.secretInputs(); len(inputs) > 0 {
		f.p("SecretInputs: []string{%s},", quotedList(inputs))
	}
	if len(l.RootFlags) > 0 {
		f.p("RootFlags: []string{%s},", quotedList(l.RootFlags))
	}
	if commandspec.On(l.Agents.RawAPI) {
		f.p("RawAPI: true,")
		p.variableTypes(f)
	}
	if describes {
		f.p("Describe: describe,")
		if llms {
			f.p("Llms: llms,")
		}
	}
	f.p("}\n")
}

// mount writes the functions that put the commands on the app's root.
func (p *plan) mount(f *goFile) {
	f.p(`// Mount adds the commands to root.
func Mount(root *cobra.Command, code Code, opts commands.Options) (*commands.App, error) {
	if err := commands.CheckCode(code); err != nil {
		return nil, err
	}
	app, err := commands.New(root, settings, opts)
	if err != nil {
		return nil, err
	}`)
	f.p("if err := app.Add(")
	for _, call := range p.children("") {
		f.p("%s(app, code),", call)
	}
	f.p(`); err != nil {
		return nil, err
	}
	return app, nil
}

// MustMount is Mount that panics.
func MustMount(root *cobra.Command, code Code, opts commands.Options) *commands.App {
	app, err := Mount(root, code, opts)
	if err != nil {
		panic(err)
	}
	return app
}
`)
}

// flagNames writes the runner's flags the app named otherwise.
func (p *plan) flagNames(f *goFile) {
	set := p.g.cfg.Flags
	if len(set) == 0 {
		return
	}
	f.p("Flags: commands.FlagNames{")
	for _, key := range sortedKeys(set) {
		s := set[key]
		if s == (commandspec.FlagSetting{}) {
			continue
		}
		var items []string
		if s.Name != "" {
			items = append(items, fmt.Sprintf("Name: %q", s.Name))
		}
		if s.Short != "" {
			items = append(items, fmt.Sprintf("Short: %q", s.Short))
		}
		if s.Off {
			items = append(items, "Off: true")
		}
		if s.Everywhere {
			items = append(items, "Everywhere: true")
		}
		f.p("%s: {%s},", flagConst(key), strings.Join(items, ", "))
	}
	f.p("},")
}

// flagConst is the library's name of a runner flag: FlagDryRun.
func flagConst(key string) string {
	names := map[string]string{
		commandspec.FlagJSON: "FlagJSON", commandspec.FlagJQ: "FlagJQ",
		commandspec.FlagDryRun: "FlagDryRun", commandspec.FlagShowSecrets: "FlagShowSecrets", commandspec.FlagNoHeaders: "FlagNoHeaders",
	}
	if name := names[key]; name != "" {
		return "commands." + name
	}
	return "commands.Flag" + strings.ToUpper(key[:1]) + key[1:]
}

// exitFor writes the switch from an API error to an exit code: the exact
// code, then a segment of it, the longest prefix, and the HTTP status.
func (p *plan) exitFor(f *goFile) {
	e := p.g.list.Errors
	codeName, statusName := "_", "_"
	if len(e.Exact)+len(e.Prefix)+len(e.Segment) > 0 {
		codeName = "code"
	}
	if len(e.HTTP) > 0 {
		statusName = "status"
	}
	f.p("// exitFor is the exit code of an API error; 0 leaves it to the rules every app\n// shares.")
	params := codeName + " string, " + statusName + " int"
	f.p("func exitFor(%s) int {", params)
	cases := func(codes map[string]int) {
		keys := map[int][]string{}
		for _, k := range sortedKeys(codes) {
			keys[codes[k]] = append(keys[codes[k]], k)
		}
		exits := make([]int, 0, len(keys))
		for exit := range keys {
			exits = append(exits, exit)
		}
		slices.Sort(exits)
		for _, exit := range exits {
			f.p("case %s:\nreturn %d", quotedList(keys[exit]), exit)
		}
	}
	if len(e.Exact) > 0 {
		f.p("switch code {")
		cases(e.Exact)
		f.p("}")
	}
	if len(e.Segment) > 0 {
		f.std["strings"] = true
		f.p("for _, part := range strings.Split(code, \".\") {\nswitch part {")
		cases(e.Segment)
		f.p("}\n}")
	}
	if len(e.Prefix) > 0 {
		f.std["strings"] = true
		prefixes := sortedKeys(e.Prefix)
		slices.SortStableFunc(prefixes, func(a, b string) int { return len(b) - len(a) })
		f.p("switch {")
		for _, k := range prefixes {
			f.p("case strings.HasPrefix(code, %q):\nreturn %d", k, e.Prefix[k])
		}
		f.p("}")
	}
	if len(e.HTTP) > 0 {
		f.p("switch {")
		for _, k := range sortedKeys(e.HTTP) {
			when := "status == " + k
			if k == commandspec.HTTP5xx {
				when = "status >= 500 && status < 600"
			}
			f.p("case %s:\nreturn %d", when, e.HTTP[k])
		}
		f.p("}")
	}
	f.p("return 0\n}")
}
