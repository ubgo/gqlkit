package commandgen

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// readAll reads every flag in the order of the arguments, then puts the
// values a hook fixed.
func (w *fn) readAll() {
	var plain []*commandspec.Arg
	for _, a := range w.c.Args {
		switch {
		case a.Field != "":
		case a.Kind == commandspec.ArgObject:
			w.object(a)
		default:
			w.read(a)
			plain = append(plain, a)
		}
	}
	for _, a := range plain {
		w.give(a)
	}
	for _, a := range w.c.Args {
		switch {
		case a.Field != "":
		case a.Kind == commandspec.ArgObject && a.Fill == nil:
			w.fills = append(w.fills, w.objectFills(a)...)
		case a.Fill != nil:
			w.fills = append(w.fills, func() { w.fill(a) })
		}
	}
}

// must is whether the command line has to give an argument.
func (w *fn) must(a *commandspec.Arg) bool {
	return w.g.needed(a)
}

// label names an argument for a person who left it out: "ID (or --id)",
// "--name (or name in --input-json)".
func (w *fn) label(a *commandspec.Arg) string {
	var ways []string
	if a.Positional > 0 {
		ways = append(ways, commandspec.EnvName(a.Name))
	}
	if a.Flag != "" {
		ways = append(ways, "--"+typedFlag(a))
	}
	if whole := w.c.Whole(a.Var); a.Field != "" && whole != nil && whole.Flag != "" {
		ways = append(ways, a.Field+" in --"+whole.Flag)
	}
	switch len(ways) {
	case 0:
		return a.Name
	case 1:
		return ways[0]
	}
	return ways[0] + " (or " + strings.Join(ways[1:], ", or ") + ")"
}

func (w *fn) missing(when string, a *commandspec.Arg) {
	w.f.p("if %s {\nreturn commands.Missing(%q)\n}", when, w.label(a))
}

// read writes how one argument that is no input object goes into its
// variable.
func (w *fn) read(a *commandspec.Arg) {
	flag := w.flags[a]
	if flag == "" {
		return
	}
	at, x := w.field(a)
	slice := strings.HasPrefix(x.goType, "[]")
	switch {
	case a.Positional > 0:
		w.readWord(a, at, x)
	case a.Secret && w.must(a):
		value := w.names.pick(lowerName(a.Name), "Value")
		w.define(value+", given", flag+".Read(c)")
		w.f.p("if !given {\nreturn %s.Missing()\n}\n%s = %s", flag, at, value)
	case a.Secret:
		w.assign(at, flag+".Optional(c)")
	case !plain(a):
		w.readJSON(a, at, x)
	case w.must(a):
		w.missing("!"+flag+".Given()", a)
		w.assign(at+", _", flag+".Get()")
	case slice, !x.omit:
		w.assign(at+", _", flag+".Get()")
	default:
		w.assign(at, flag+".Optional()")
	}
}

// readWord reads an argument given by its word, or the flag in its stead.
func (w *fn) readWord(a *commandspec.Arg, at string, x goField) {
	call := fmt.Sprintf("%s.Word(words, %d)", w.flags[a], a.Positional-1)
	if strings.HasPrefix(x.goType, "[]") && !w.must(a) {
		w.assign(at+", _", call)
		return
	}
	value := w.names.pick(lowerName(a.Name), "Value")
	w.define(value+", given", call)
	if w.must(a) {
		w.missing("!given", a)
		w.f.p("%s = %s", at, value)
		return
	}
	if !x.omit { // a hook's Default of a required argument, whose zero may be typed
		v, _ := w.fixed(a)
		w.f.p("if !given {\n%s = %s\n}\n%s = %s", value, w.value(w.f, x, v), at, value)
		return
	}
	w.f.p("if given {\n%s = &%s\n}", at, value)
}

// readJSON reads an argument that is a list of JSON, or raw JSON.
func (w *fn) readJSON(a *commandspec.Arg, at string, x goField) {
	flag, t := w.flags[a], w.g.typeOf(w.c, a)
	if t.Elem == nil {
		if w.must(a) {
			w.missing("!"+flag+".Given()", a)
		}
		w.assign(at, flag+".Raw()")
		return
	}
	list := func() {
		obj := w.names.pick(lowerName(a.Name), "Object")
		w.define(obj, fmt.Sprintf("%s.List(%q)", flag, a.Name))
		w.try(fmt.Sprintf("%s.CheckList(%s)", obj, w.check(t.Elem, false)))
		w.f.use(x.goType)
		w.assign(at, fmt.Sprintf("commands.Decode[%s](%s)", x.goType, obj))
	}
	if w.must(a) {
		w.missing("!"+flag+".Given()", a)
		list()
		return
	}
	w.block(flag+".Given()", list)
}

// fixed is the value a hook or the paging gives an argument, and whether the
// person may give another.
func (w *fn) fixed(a *commandspec.Arg) (v any, always bool) {
	if a.Set != nil {
		return a.Set, true
	}
	if v := w.g.sent[a]; v != nil {
		return v, false
	}
	return w.g.pageStart[a], false
}

// give puts the value a hook fixed into a variable: Set, or a Default where
// the person gave none.
func (w *fn) give(a *commandspec.Arg) {
	v, always := w.fixed(a)
	if v == nil {
		return
	}
	at, x := w.field(a)
	value := fmt.Sprintf("%s = %s", at, x.wrapped(w.value(w.f, x, v)))
	switch {
	case always || !has(a) || w.g.isRunnerLimit(w.c, a):
		w.f.p("%s", value)
	case strings.HasPrefix(x.goType, "*") || strings.HasPrefix(x.goType, "[]") || x.goType == "json.RawMessage":
		w.f.p("if %s == nil {\n%s\n}", at, value)
	case a.Positional > 0: // readWord gave it
	default: // a required value, whose zero may have been typed
		w.f.p("if !%s.Given() {\n%s\n}", w.flags[a], value)
	}
}

// notNil makes the nil a function gives for a required list the empty list that
// is sent for it, so that a question and a dry run show that too.
func (w *fn) notNil(at string, x goField) {
	if strings.HasPrefix(x.goType, "[]") {
		w.f.use(x.goType)
		w.f.p("if %s == nil {\n%s = %s{}\n}", at, at, x.goType)
	}
}

// fillCall is what is written after commands.Fill for one argument.
func (w *fn) fillCall(a *commandspec.Arg) string {
	return fmt.Sprintf("(c, %q, code.%s%s)", a.Name, a.Fill.Code, w.heldTo(a))
}

// heldTo is the check of a value the app's Go gives, as one more argument. It
// is "" where every value of its Go type is one the server takes, and for an ID,
// since a blank one is no value.
func (w *fn) heldTo(a *commandspec.Arg) string {
	t := w.g.typeOf(w.c, a)
	if w.g.narrows(w.c, a) {
		return ", " + w.choicesCheck(t, a)
	}
	switch one := w.checkOne(&ast.Type{NamedType: t.Name()}); {
	case one == "commands.CheckString", one == "commands.CheckBool", one == "commands.CheckAny",
		one == "commands.CheckID" && t.Elem == nil:
		return ""
	}
	return ", " + w.checkOne(t)
}

// fill writes the call of the app's Go for one argument.
func (w *fn) fill(a *commandspec.Arg) {
	at, x := w.field(a)
	call := func() {
		path := w.fillCall(a)
		if x.omit && (strings.HasPrefix(x.goType, "[]") || x.goType == "json.RawMessage") {
			value := w.names.pick(lowerName(a.Name), "Fill")
			w.define(value, "commands.FillOptional"+path)
			w.f.p("if %s != nil {\n%s = *%s\n}", value, at, value)
			return
		}
		if x.omit {
			w.assign(at, "commands.FillOptional"+path)
			return
		}
		w.assign(at, "commands.Fill"+path)
		w.notNil(at, x)
	}
	switch {
	case !has(a):
		call()
	case x.omit:
		w.block(at+" == nil", call)
	default:
		w.block("!"+w.flags[a]+".Given()", call)
	}
}
