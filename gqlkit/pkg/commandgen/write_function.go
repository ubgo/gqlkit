package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// fn writes the function of one generated command. What a person gives is
// read first, each flag once, then checked; then the app's Go fills in the
// rest, which may cost a request; then comes the question, and the request.
type fn struct {
	*plan
	f     *goFile
	c     *commandspec.Command
	names nameSet
	// flags are the variables of the flags, objects of the input objects and
	// values where the Go value of an object is.
	flags           map[*commandspec.Arg]string
	objects, values map[string]string
	// fills run after everything the person gave was read and checked.
	fills []func()
	// checks are functions of this command's own, for objects a hook narrows.
	checks []string
	// hasErr says, for each open block, that err is declared; early that the
	// function has to declare it before anything else.
	hasErr []bool
	early  bool
}

func newFn(p *plan, f *goFile, c *commandspec.Command) *fn {
	return &fn{
		plan: p, f: f, c: c, names: nameSet{}, flags: map[*commandspec.Arg]string{},
		objects: map[string]string{}, values: map[string]string{}, hasErr: []bool{false},
	}
}

func (p *plan) function(f *goFile, c *commandspec.Command) {
	w := newFn(p, f, c)
	words := c.PositionalArgs()
	use, args := c.Name[strings.LastIndex(c.Name, " ")+1:], fmt.Sprintf("commands.Words(%d)", len(words))
	for _, a := range words {
		if use += " " + usageWord(commandspec.EnvName(a.Name), w.must(a), a.Variadic); a.Variadic {
			args = "commands.AnyWords()"
		}
	}
	code := "code"
	if !p.usesCode(c) {
		code = "_"
	}
	f.p("func %s(app *commands.App, %s Code) *cobra.Command {", p.funcs[c], code)
	p.cobraCommand(f, c, use, args)
	w.declareFlags()
	if c.Confirm != nil {
		f.p("app.%s(cmd)", map[bool]string{false: "Asks", true: "Risky"}[risky(c)])
	}
	p.output(f, c, "out := ")
	if !slices.Contains(c.NoFlags, commandspec.FlagDryRun) {
		f.p("app.DryRun(cmd)")
	}
	param := "_"
	if len(words) > 0 {
		param = "words"
	}
	if slices.ContainsFunc(words, func(a *commandspec.Arg) bool { return len(a.Choices) > 0 }) {
		names := make([]string, len(words))
		for i, a := range words {
			names[i] = w.flags[a]
		}
		f.p("cmd.ValidArgsFunction = commands.CompleteWords(%s)", strings.Join(names, ", "))
	}
	f.p("app.Run(cmd, func(c *commands.Ctx, %s []string) error {", param)
	f.p("var vars %s", p.vars[c].name)
	start := f.body.Len()
	w.readAll()
	if !wrapped(c) {
		w.fits()
	}
	for _, fill := range w.fills {
		fill()
	}
	f.p("")
	w.confirm()
	w.send()
	if w.early {
		rest := string(f.body.Bytes()[start:])
		f.body.Truncate(start)
		f.p("var err error")
		f.body.WriteString(rest)
	}
	f.p("})\nreturn cmd\n}\n")
	for _, check := range w.checks {
		f.p("%s", check)
	}
}

// fits writes the check of --jq against the made-up answers.
func (w *fn) fits() {
	if samples, _ := w.g.samples(w.c); len(samples) > 0 {
		w.try(fmt.Sprintf("commands.Fits(c, %s)", w.ops[w.c]))
	}
}

// usesCode is whether a command's function calls the app's Go.
func (p *plan) usesCode(c *commandspec.Command) bool {
	return wrapped(c) || c.Confirm != nil && (c.Confirm.If != "" || len(c.Confirm.With) > 0) || len(p.outputCode(c)) > 0 ||
		slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Fill != nil })
}

// block writes a condition's block; a variable declared in it ends with it.
func (w *fn) block(when string, body func()) {
	w.f.p("if %s {", when)
	w.hasErr = append(w.hasErr, w.hasErr[len(w.hasErr)-1])
	body()
	w.hasErr = w.hasErr[:len(w.hasErr)-1]
	w.f.p("}")
}

// try writes a call that may fail.
func (w *fn) try(call string) { w.f.p("if err := %s; err != nil {\nreturn err\n}", call) }

// define declares variables from a call that may fail.
func (w *fn) define(names, call string) {
	w.f.p("%s, err := %s\nif err != nil {\nreturn err\n}", names, call)
	w.hasErr[len(w.hasErr)-1] = true
}

// assign sets something that is there from a call that may fail.
func (w *fn) assign(to, call string) {
	if !w.hasErr[len(w.hasErr)-1] {
		w.early = true
	}
	w.f.p("if %s, err = %s; err != nil {\nreturn err\n}", to, call)
}

// field is the variable of an argument and what is known of it.
func (w *fn) field(a *commandspec.Arg) (at string, x goField) {
	i := slices.IndexFunc(w.vars[w.c].fields, func(x goField) bool { return x.json == a.Var })
	x = w.vars[w.c].fields[i]
	return "vars." + x.name, x
}

// has is whether the command line can give an argument.
func has(a *commandspec.Arg) bool { return a.Flag != "" || a.Positional > 0 }

// declareFlags writes one line per flag, in the order of the arguments. The
// runner's --limit and --all stand where the page size does when that is
// called limit, else last.
func (w *fn) declareFlags() {
	g, f, c := w.g, w.f, w.c
	rename := func(key string) {
		if name := g.renamed[c][key]; name != "" {
			own, short, _ := commandspec.FlagFor(g.cfg.Flags, key)
			f.p("app.Rename(cmd, %s, %q) // --%s is the API's argument", flagConst(key), withShort(name, short), own)
		}
	}
	paging := func() {
		rename(commandspec.FlagLimit)
		rename(commandspec.FlagAll)
		f.p("limitFlag := commands.LimitFlag(cmd, app, %q)", w.g.limitDoc(c))
		f.p("allFlag := commands.AllFlag(cmd, app)")
	}
	placed := c.Paging == nil
	if c.Paging != nil {
		w.names["limitFlag"], w.names["allFlag"] = true, true
	}
	for _, a := range c.Args {
		switch {
		case g.isRunnerLimit(c, a):
			paging()
			placed = true
		case has(a):
			name := a.Flag
			if name == "" {
				name = a.Name
			}
			w.flags[a] = w.names.pick(lowerName(strings.TrimSuffix(name, "-file")), "Flag")
			f.p("%s := %s", w.flags[a], w.flag(a))
		}
	}
	if !placed {
		paging()
	}
	for _, key := range commandspec.GlobalFlagValues {
		if key != commandspec.FlagLimit && key != commandspec.FlagAll {
			rename(key)
		}
	}
}

// flag is the constructor of an argument's flag.
func (w *fn) flag(a *commandspec.Arg) string {
	g := w.g
	t := g.typeOf(w.c, a)
	cmd, name := "cmd", withShort(a.Flag, a.Short)
	if a.Flag == "" {
		cmd, name = "nil", commandspec.EnvName(a.Name) // given by its word alone
	}
	at := fmt.Sprintf("(%s, %q, %q", cmd, name, g.flagDoc(w.c, a))
	switch {
	case a.Secret:
		return "commands.SecretFlag" + at + ")"
	case a.File && a.Flag == "":
		return w.asScalar(t, fmt.Sprintf("commands.FileWord(cmd, %q)", name)) // reading a file needs the run
	case a.File:
		return w.asScalar(t, "commands.FileFlag"+at+")")
	case a.Bool != nil:
		return fmt.Sprintf("commands.SwitchFlag%s, %s, %s)", at, w.flagText(w.f, t, a.Bool.True), w.flagText(w.f, t, a.Bool.False))
	case a.Invert != nil:
		return "commands.InvertFlag" + at + ")"
	case !plain(a):
		flag := "commands.JSONFlag" + at + ")"
		if g.objectList(w.c, a) {
			flag = "commands.JSONListFlag" + at + ")"
		}
		if secrets := g.secretsIn(w.c, a); len(secrets) > 0 {
			flag += ".Secrets(" + quotedList(secrets) + ")"
		}
		if t.Elem == nil && t.NonNull && a.Kind == commandspec.ArgJSON {
			flag += ".NotNull()"
		}
		return flag
	}
	flag := "commands." + plainFlag(a, t.Name()) + at
	if len(a.Choices) > 0 {
		flag += ", " + w.choices(w.f, w.c, a)
	}
	flag += ")"
	if len(a.Choices) == 0 {
		flag = w.asScalar(t, flag)
	}
	if near := g.nearChoices(a, t); len(near) > 0 {
		flag += ".Without(" + w.listed(w.f, t, near) + ")"
	}
	switch {
	case !a.List:
		return flag
	case g.splits(a):
		return "commands.RepeatOrCommas(" + flag + ")"
	}
	return "commands.Repeat(" + flag + ")"
}

// asScalar is a flag of a text as one of the scalar's own type.
func (w *fn) asScalar(t *ast.Type, flag string) string {
	if !w.g.saidText(t.Name()) {
		return flag
	}
	return "commands.As[" + w.typeNames[t.Name()] + "](" + flag + ")"
}

// plainFlag is the constructor for one plain value.
func plainFlag(a *commandspec.Arg, typeName string) string {
	switch a.Kind {
	case commandspec.ArgInt:
		if typeName == "Int" {
			return "IntFlag"
		}
		return "WholeFlag"
	case commandspec.ArgFloat:
		return "FloatFlag"
	case commandspec.ArgBool:
		return "BoolFlag"
	case commandspec.ArgTime:
		return "TimeFlag"
	case commandspec.ArgDate:
		return "DateFlag"
	}
	switch {
	case len(a.Choices) > 0:
		return "EnumFlag"
	case typeName == "ID":
		return "IDFlag"
	}
	return "StringFlag"
}
