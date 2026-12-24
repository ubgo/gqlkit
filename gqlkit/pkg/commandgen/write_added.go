package commandgen

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// customField is one field of the struct a handler is given.
type customField struct{ name, goType, doc string }

// added writes a command the app wrote in Go: the struct of what it is given
// and the function that reads it.
func (p *plan) added(f *goFile, c *commandspec.Command) {
	words, _ := customWords(c) // checkAdded told a fault
	x := c.Custom
	var fields []customField
	body := newGoFile("")
	for i, w := range words {
		field := goName(w.name)
		goType, doc := "string", fmt.Sprintf("%s is the word %s", field, w.name)
		if w.list {
			goType, doc = "[]string", fmt.Sprintf("%s are the words %s", field, w.name)
		}
		if w.optional && !w.list {
			doc += `, "" when left out`
		}
		fields = append(fields, customField{field, goType, doc + "."})
		w.read(body, i, field)
	}
	for _, name := range sortedKeys(x.Flags) {
		flag := x.Flags[name]
		field := goName(name)
		goType := customTypes[flag.Type]
		doc := fmt.Sprintf("%s is --%s", field, name)
		if text := commandspec.LineText(flag.Doc); text != "" {
			doc += ": " + strings.TrimSuffix(text, ".")
		}
		fields = append(fields, customField{field, goType, doc + "."})
		if flag.Type == commandspec.CustomFlagDuration {
			f.std["time"] = true
		}
		variable := lowerName(name) + "Flag"
		if flag.Required {
			body.p("if !%s.Given() {\nreturn commands.Missing(%q)\n}", variable, "--"+name)
		}
		body.p("if in.%s, _, err = %s.Get(); err != nil {\nreturn err\n}", field, variable)
	}
	if x.Passthrough {
		fields = append(fields, customField{"Passthrough", "[]string", "Passthrough is everything after --."})
	}
	p.handlerStruct(f, c, fields)
	p.addedFunction(f, c, words, body)
}

// read writes how the word at place i is read.
func (w customWord) read(body *goFile, i int, field string) {
	flag := lowerName(w.name) + "Flag"
	if w.optional {
		body.p("if in.%s, _, err = %s.Word(words, %d); err != nil {\nreturn err\n}", field, flag, i)
		return
	}
	given := lowerName(w.name) + "Given"
	body.p("var %s bool", given)
	body.p("if in.%s, %s, err = %s.Word(words, %d); err != nil {\nreturn err\n}", field, given, flag, i)
	body.p("if !%s {\nreturn commands.Missing(%q)\n}", given, w.name)
}

func (p *plan) handlerStruct(f *goFile, c *commandspec.Command, fields []customField) {
	f.p("// %s is what `%s` is given.", p.inputs[c], p.typed(c))
	if len(fields) == 0 {
		f.p("type %s struct{}\n", p.inputs[c])
		return
	}
	f.p("type %s struct {", p.inputs[c])
	for _, x := range fields {
		f.p("// %s\n%s %s", x.doc, x.name, x.goType)
	}
	f.p("}\n")
}

func (p *plan) addedFunction(f *goFile, c *commandspec.Command, words []customWord, body *goFile) {
	x := c.Custom
	use := c.Name[strings.LastIndex(c.Name, " ")+1:]
	args := fmt.Sprintf("commands.Words(%d)", len(words))
	for i, w := range words {
		use += " " + x.Positional[i]
		if w.list {
			args = "commands.AnyWords()"
		}
	}
	if x.Passthrough {
		args = fmt.Sprintf("commands.WordsThenCommand(%d)", len(words))
		use += " [flags] -- COMMAND..." // cobra would put them last, where they are the program's
	}
	f.p("func %s(app *commands.App, code Code) *cobra.Command {", p.funcs[c])
	p.cobraCommand(f, c, use, args)
	for _, w := range words {
		flag := fmt.Sprintf("commands.StringFlag(nil, %q, \"\")", w.name)
		if w.list {
			flag = "commands.Repeat(" + flag + ")"
		}
		f.p("%sFlag := %s", lowerName(w.name), flag)
	}
	for _, name := range sortedKeys(x.Flags) {
		f.p("%sFlag := %s", lowerName(name), p.customFlag(name, x.Flags[name]))
	}
	if asks(c) {
		f.p("app.%s(cmd)", map[bool]string{false: "Asks", true: "Risky"}[risky(c)])
	}
	if x.DryRun {
		f.p("app.DryRun(cmd)")
	}
	if c.Output != nil {
		p.output(f, c, "")
	}
	param := "_"
	if len(words) > 0 || x.Passthrough {
		param = "words"
	}
	f.p("app.Run(cmd, func(c *commands.Ctx, %s []string) error {\nvar in %s", param, p.inputs[c])
	if body.body.Len() > 0 {
		f.p("var err error")
	}
	if x.Passthrough {
		before := "_"
		if len(words) > 0 {
			before = "words"
		}
		f.p("%s, in.Passthrough = c.SplitCommand(words)", before)
	}
	f.body.Write(body.body.Bytes())
	if c.Confirm != nil {
		w := newFn(p, f, c)
		w.question(c.Confirm)
	}
	f.p("return commands.Handle(c, code.%s, in)\n})\nreturn cmd\n}\n", codeName(c))
}

// customFlag is the constructor of a flag of a command written in Go.
func (p *plan) customFlag(name string, x *commandspec.CustomFlag) string {
	at := fmt.Sprintf("(cmd, %q, %q", withShort(name, x.Short), p.g.customDoc(x))
	kind := map[string]string{commandspec.CustomFlagBool: "BoolFlag", commandspec.CustomFlagInt: "IntFlag", commandspec.CustomFlagDuration: "DurationFlag"}[x.Type]
	switch {
	case kind != "":
	case len(x.Choices) > 0:
		kind, at = "EnumFlag", at+", "+quotedList(x.Choices)
	default:
		kind = "StringFlag"
	}
	flag := "commands." + kind + at + ")"
	switch {
	case x.Type != commandspec.CustomFlagList:
		return flag
	case p.g.customSplits(x):
		return "commands.RepeatOrCommas(" + flag + ")"
	}
	return "commands.Repeat(" + flag + ")"
}
