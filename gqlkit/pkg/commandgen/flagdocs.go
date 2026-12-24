package commandgen

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagDoc is the help of an argument's flag: its text in the schema, what the
// flag takes, and what holds when it is left out.
func (g *generator) flagDoc(c *commandspec.Command, a *commandspec.Arg) string {
	word := ""
	if a.Positional > 0 {
		word = "the word " + commandspec.EnvName(a.Name) + " or this flag"
		if a.Variadic {
			word = "the words " + commandspec.EnvName(a.Name) + " or this flag, repeated"
		}
	}
	lead, marks := "", []string{}
	needed := a.Required && a.Kind != commandspec.ArgObject && g.givenBy(a) == "" && g.pageStart[a] == nil
	switch {
	case needed && word != "":
		lead = "(required: " + word + ")"
	case needed:
		lead = "(required)"
	case word != "":
		marks = append(marks, word)
	case g.neededBeside(a):
		marks = append(marks, "required with another field of "+parentOf(a))
	}
	takes := g.takesDoc(c, a)
	if a.List && word == "" && (plain(a) || g.objectList(c, a)) {
		repeat := "repeat it"
		if g.splits(a) {
			repeat = "repeat it, or split at commas"
		}
		marks = append(marks, repeat)
	}
	if def := g.defaultDoc(c, a); def != "" {
		marks = append(marks, def)
	}
	doc := commandspec.LineText(a.Doc)
	if doc != "" && takes != "" && !commandspec.EndsSentence(doc) {
		doc += "."
	}
	mark := ""
	if len(marks) > 0 {
		mark = "(" + strings.Join(marks, "; ") + ")"
	}
	return commandspec.LineText(strings.Join([]string{lead, doc, takes, mark}, " "))
}

// takesDoc says what a flag takes, "" where its type needs no word.
func (g *generator) takesDoc(c *commandspec.Command, a *commandspec.Arg) string {
	takes := ""
	switch {
	case a.Bool != nil:
		takes = fmt.Sprintf("--%s is %s, --%s=false is %s", a.Flag, a.Bool.True, a.Flag, a.Bool.False)
	case a.Invert != nil:
		takes = "sends the opposite of " + a.Name
	case a.File:
		takes = "a file, or - for stdin"
	case !plain(a):
		takes = g.jsonDoc(c, a)
	case len(a.Choices) > 0 && a.List:
		takes = "of " + choiceList(a.Choices)
	case len(a.Choices) > 0:
		takes = "one of " + choiceList(a.Choices)
	case a.Kind == commandspec.ArgTime:
		takes = "a time (RFC 3339), a day, or an age: 7d (a week ago), +7d (a week ahead)"
	case a.Kind == commandspec.ArgDate:
		takes = "a day (YYYY-MM-DD) or an age: 7d (a week ago), +7d (a week ahead)"
	}
	if by := g.pagedBy(c, a); by != "" && takes == "" && a.Doc == "" {
		takes = pageDocs[by]
	}
	return takes
}

var pageDocs = map[string]string{
	"Limit": "the page size", "Offset": "start here", "Cursor": "start after this cursor", "Page": "start at this page",
}

// jsonDoc says what a flag takes as JSON.
func (g *generator) jsonDoc(c *commandspec.Command, a *commandspec.Arg) string {
	how := "JSON, @file or - for stdin"
	if len(g.secretsIn(c, a)) > 0 && a.Kind != commandspec.ArgObject {
		how = "@file or - for stdin, it holds a secret"
	}
	name := commandspec.NamedType(a.Type)
	switch {
	case a.Kind == commandspec.ArgObject:
		return "the whole " + name + g.mustHold(c, a) + ": " + how
	case g.objectList(c, a):
		return article(strings.ToLower(name)) + " " + name + " or a list of them" + g.mustHold(c, a) + ": " + how
	case a.List:
		doc := "the whole list as " + how
		if x := g.itemsOf(c, a); x != nil {
			if x.Kind == commandspec.ArgEnum {
				return doc + "; each value one of " + choiceList(x.Choices)
			}
			return doc + "; each value " + x.Kind
		}
		return doc
	}
	return how
}

// itemsOf is what the inmost items of a list of lists are; nil for any other
// argument, and for items of any JSON.
func (g *generator) itemsOf(c *commandspec.Command, a *commandspec.Arg) *aboutItems {
	t := g.typeOf(c, a)
	kind := g.kindOf(t.Name())
	if t.Elem == nil || t.Elem.Elem == nil || kind == commandspec.ArgJSON || kind == commandspec.ArgObject || g.anyScalar(t.Name()) {
		return nil
	}
	return &aboutItems{Type: t.Name(), Kind: kind, Choices: enumValues(g.schema.Types[t.Name()])}
}

// mustHold names the fields the JSON of an input object needs, where no flag
// of its own says so.
func (g *generator) mustHold(c *commandspec.Command, a *commandspec.Arg) string {
	var names []string
	for _, f := range g.inputType(commandspec.NamedType(a.Type)).Fields {
		if f.Type.NonNull && f.DefaultValue == nil && c.Arg(a.Name+"."+f.Name) == nil && c.Whole(a.Name+"."+f.Name) == nil {
			names = append(names, f.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return " (must hold " + strings.Join(names, ", ") + ")"
}

// limitDoc is the help of --limit on a paged command.
func (g *generator) limitDoc(c *commandspec.Command) string {
	doc := runnerDocs[commandspec.FlagLimit]
	if a := c.Arg(c.Paging.Limit); a != nil && a.Default != nil && g.isRunnerLimit(c, a) {
		doc += "; one page without it (default " + docValue(a.Default) + ")"
	}
	return doc
}

// objectList is whether an argument is a plain list of input objects: its
// flag is given once per object. Any other list of JSON is given whole, since
// an item may be a list too.
func (g *generator) objectList(c *commandspec.Command, a *commandspec.Arg) bool {
	t := g.typeOf(c, a)
	return t.Elem != nil && t.Elem.Elem == nil && g.inputType(t.Name()) != nil
}

// neededBeside is whether a field must be there once its optional object is.
func (g *generator) neededBeside(a *commandspec.Arg) bool {
	return a.Field != "" && !a.Required && a.Kind != commandspec.ArgObject &&
		strings.HasSuffix(a.Type, "!") && a.Default == nil && g.givenBy(a) == ""
}

// defaultDoc says what an argument is when nobody gives it.
func (g *generator) defaultDoc(c *commandspec.Command, a *commandspec.Arg) string {
	without, differs := g.twoDefaults(c, a)
	switch {
	case a.Fill != nil:
		return "from the app when left out"
	case differs:
		own := "none"
		if a.Default != nil {
			own = docValue(a.Default)
		}
		return "default " + docValue(without) + ", or " + own + " once another field of " + parentOf(a) + " is given"
	case a.Default == nil:
		return ""
	case a.Kind == commandspec.ArgObject && g.hasFieldFlags(c, a):
		return "default " + docValue(a.Default) + ", which any field flag replaces"
	}
	def := a.Default
	if on, isBool := def.(bool); isBool && a.Invert != nil {
		def = !on // what the switch is, not what it sends
	}
	return "default " + docValue(def)
}

// hasFieldFlags is whether a flag gives a field of an object.
func (g *generator) hasFieldFlags(c *commandspec.Command, whole *commandspec.Arg) bool {
	return slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Flag != "" && strings.HasPrefix(a.Name, whole.Name+".") })
}

// parentOf is the object a field stands in, as its flags name it: "style",
// or the argument itself.
func parentOf(a *commandspec.Arg) string {
	if i := strings.LastIndex(a.Field, "."); i >= 0 {
		return a.Field[:i]
	}
	return a.Var
}

// choiceList are choices in a help text, the first of many.
func choiceList(choices []string) string {
	if len(choices) <= maxInlineValues {
		return strings.Join(choices, "|")
	}
	return fmt.Sprintf("%s|... (%d more; describe --json lists them all)", strings.Join(choices[:maxInlineValues], "|"), len(choices)-maxInlineValues)
}

// docValue is a default as a person would type it.
func docValue(v any) string {
	if s, isText := v.(string); isText && s != "" && strings.TrimSpace(s) == s {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// customDoc is the help of a flag of a command written in Go.
func (g *generator) customDoc(x *commandspec.CustomFlag) string {
	lead, takes, mark := "", "", ""
	if x.Required {
		lead = "(required)"
	}
	switch {
	case len(x.Choices) > 0:
		takes = "one of " + choiceList(x.Choices)
	case x.Type == commandspec.CustomFlagDuration:
		takes = "a length of time: 90m, 1h30m, 7d or 2w"
	}
	if x.Type == commandspec.CustomFlagList {
		mark = "(repeat it)"
		if g.customSplits(x) {
			mark = "(repeat it, or split at commas)"
		}
	}
	doc := commandspec.LineText(x.Doc)
	if doc != "" && takes != "" && !commandspec.EndsSentence(doc) {
		doc += "."
	}
	return commandspec.LineText(strings.Join([]string{lead, doc, takes, mark}, " "))
}

// customSplits is whether a list flag of a command written in Go splits at
// commas.
func (g *generator) customSplits(x *commandspec.CustomFlag) bool {
	return g.list.Flags.Lists.Comma == commandspec.CommaAll || len(x.Choices) > 0
}
