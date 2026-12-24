package commandgen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// noValue is what a question shows for an argument that is not given and has
// no default.
const noValue = "(none)"

// confirm writes the arguments a condition or a wrapper is given, and the
// question.
func (w *fn) confirm() {
	q := w.c.Confirm
	if q == nil {
		return
	}
	if q.If == "" {
		w.question(q)
		return
	}
	w.f.p("args := %s", w.argsLiteral())
	w.block(fmt.Sprintf("commands.When(c, args.withDefaults(), code.%s)", q.If), func() { w.question(q) })
}

// argsLiteral is the arguments struct of what the variables hold.
func (w *fn) argsLiteral() string {
	args := w.argTypes[w.c]
	var parts []string
	for _, x := range args.fields {
		for _, v := range w.vars[w.c].fields {
			if v.json == x.json {
				parts = append(parts, x.name+": vars."+v.name)
			}
		}
	}
	return args.name + "{" + strings.Join(parts, ", ") + "}"
}

// question writes the words of a question, and the question.
func (w *fn) question(q *commandspec.Confirm) {
	words := map[string]string{}
	var parts []string
	text := func(s string) {
		if s != "" {
			parts = append(parts, strconv.Quote(s))
		}
	}
	rest := q.Message
	for {
		at := placeholder.FindStringIndex(rest)
		if at == nil {
			break
		}
		text(rest[:at[0]])
		name := strings.Trim(rest[at[0]:at[1]], "{}")
		rest = rest[at[1]:]
		if words[name] == "" {
			if code, with := q.With[name]; with {
				words[name] = w.names.pick(lowerName(name), "Word")
				w.define(words[name], fmt.Sprintf("commands.FillWord(c, %q, code.%s)", name, code))
			} else {
				words[name] = w.shown(w.g.wordArgs(w.c, name)[0])
			}
		}
		parts = append(parts, words[name])
	}
	text(rest)
	w.try("c.Confirm(" + strings.Join(parts, " + ") + ")")
}

// shown is an argument in a question: what is sent, else the schema's default,
// else noValue.
func (w *fn) shown(a *commandspec.Arg) string {
	at, x := w.field(a)
	if a.Field == "" && !x.omit {
		return fmt.Sprintf("commands.Word(c, %q, %s)", a.Name, at)
	}
	word := w.names.pick(lowerName(strings.ReplaceAll(a.Name, ".", "-")), "Word")
	none := noValue
	if d := w.g.defaults[a]; d != nil {
		none = docValue(d)
	}
	otherwise := fmt.Sprintf("if %s == \"\" {\n%s = %q\n}", word, word, none)
	if a.Field == "" {
		w.f.p("%s := commands.Word(c, %q, %s)", word, a.Name, at)
		w.f.p("%s", otherwise)
		return word
	}
	// What the server takes while an object on the way is left out.
	without, differs := make([]string, strings.Count(a.Field, ".")+1), false
	for level := range without {
		without[level] = none
		if v, set := w.g.defaultWithout(w.c, a, level); set {
			without[level] = noValue
			if v != nil {
				without[level] = docValue(v)
			}
		}
		differs = differs || without[level] != none
	}
	if !differs {
		w.f.p("%s := \"\"", word)
		w.shownIn(a, x, at, word, nil, "")
		w.f.p("%s", otherwise)
		return word
	}
	w.f.p("%s := %q", word, without[0])
	w.shownIn(a, x, at, word, without[1:], otherwise)
	return word
}

// shownIn sets word to an argument that may stand in objects that are not
// there. without are its words while the objects below the argument are not
// there, and otherwise sets it where its own object leaves it out.
func (w *fn) shownIn(a *commandspec.Arg, x goField, at, word string, without []string, otherwise string) {
	names := strings.Split(a.Field, ".")
	closing := 0
	for i, name := range names {
		if i > 0 && i <= len(without) {
			w.f.p("%s = %q", word, without[i-1])
		}
		switch {
		case strings.HasPrefix(x.goType, "*"):
			w.f.p("if %s != nil {", at)
			closing++
		case strings.HasPrefix(x.goType, "commands.Opt["):
			value := w.names.pick(lowerName(x.json), "Value")
			w.f.p("if %s, ok := %s.Get(); ok {", value, at)
			at = value
			closing++
		}
		for _, f := range w.inputTypes[x.typ.Name()].fields {
			if f.json == name {
				at, x = at+"."+f.name, f
				break
			}
		}
	}
	w.f.p("%s = commands.Word(c, %q, %s)", word, a.Name, at)
	if otherwise != "" {
		w.f.p("%s", otherwise)
	}
	for range closing {
		w.f.p("}")
	}
}

// send writes the request and what prints its answer.
func (w *fn) send() {
	f, c := w.f, w.c
	op := w.ops[c]
	if c.Paging != nil {
		f.p("return commands.Pages(c, out, %s, vars, %s, commands.PageRequest{Limit: limitFlag, All: allFlag})", op, w.pages())
		return
	}
	if !wrapped(c) {
		f.p("return commands.Run(c, out, %s, vars)", op)
		return
	}
	args := "args"
	if c.Confirm == nil || c.Confirm.If == "" {
		args = w.argsLiteral()
	}
	f.p("return commands.Wrap(c, %s, code.%s, func() error {\nreturn commands.Run(c, out, %s, vars)\n})", args, codeName(c), op)
}

// pages is the paging of a command: the arguments, the fields of the answer
// and the limits.
func (w *fn) pages() string {
	p := w.c.Paging
	var parts, limits []string
	name := func(field, v string) {
		if v != "" {
			parts = append(parts, fmt.Sprintf("%s: %q", field, v))
		}
	}
	number := func(field string, v int) {
		if v != 0 {
			limits = append(limits, fmt.Sprintf("%s: %d", field, v))
		}
	}
	style := ""
	switch p.Style {
	case commandspec.PagingOffset:
		style = "OffsetPages"
		name("LimitVar", p.Limit)
		name("OffsetVar", p.Offset)
		name("Items", p.Items)
		name("Total", p.Total)
		if start := w.g.defaults[w.c.Arg(p.Offset)]; start != nil {
			n, _ := strconv.Atoi(fmt.Sprint(start))
			number("Start", n)
		}
	case commandspec.PagingCursor:
		style = "CursorPages"
		name("LimitVar", p.Limit)
		name("CursorVar", p.Cursor)
		name("Next", p.Next)
		name("Items", p.Items)
	case commandspec.PagingRelay:
		style = "RelayPages"
		name("FirstVar", p.Limit)
		name("AfterVar", p.Cursor)
		name("Items", p.Items)
	default:
		style = "NumberPages"
		name("PageVar", p.Page)
		name("LimitVar", p.Limit)
		name("HasNext", p.HasNext)
		name("TotalPages", p.TotalPages)
		name("Items", p.Items)
		limits = append(limits, fmt.Sprintf("Start: %d", p.FirstPage()))
	}
	number("PageSize", w.g.pageSize(p))
	number("Max", p.Max)
	number("MaxItems", w.g.list.Paging.MaxItems)
	return "commands." + style + "{\n" + strings.Join(parts, ", ") + ",\n" + strings.Join(limits, ", ") + ",\n}"
}
