package harness

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// flags are the ways to type each flag of the command, each with a mark of its
// own.
func (w *sweeper) flags() []typed {
	var out []typed
	for _, f := range w.c.Flags {
		out = append(out, w.flag(f))
	}
	for _, f := range w.page.AppFlags {
		if slices.Contains(w.s.RootFlags, f.Flag) {
			w.marks++
			mark := "swept" + strconv.Itoa(w.marks)
			out = append(out, typed{name: "--" + f.Flag, words: []string{"--" + f.Flag, mark}, mark: mark})
		}
	}
	on := func(key string, words ...string) {
		if name := w.runner(key); name != "" {
			out = append(out, typed{name: "--" + name, key: key, words: append([]string{"--" + name}, words...)})
		}
	}
	for _, key := range []string{"json", "all", "yes", "force", "dry-run", "show-secrets", "no-headers"} {
		on(key)
	}
	on("jq", `"sweptjq"`)
	on("select", "sweptname: __typename")
	on("limit", "1")
	if w.c.Output == nil {
		return out
	}
	key, name := "output", w.runner("output")
	if w.c.Output.FormatFlag != "" {
		key, name = "format", w.c.Output.FormatFlag
	}
	for _, format := range w.c.Output.Formats {
		if name != "" {
			out = append(out, typed{name: "--" + name + " " + format, key: key, mark: format, words: []string{"--" + name, format}})
		}
	}
	return out
}

// flag types one flag of the command.
func (w *sweeper) flag(f sweepFlag) typed {
	w.marks++
	x := typed{name: "--" + f.Flag, arg: f.Arg, item: f.Repeat}
	t, _ := w.typeOf(f.Arg)
	kind := f.Kind
	if f.Stdin != "" {
		kind = f.Stdin
	}
	if f.Arg == "" && strings.HasSuffix(f.Flag, "-stdin") {
		x.words, x.mark = []string{x.name}, "swept"+strconv.Itoa(w.marks) // the handler reads it
		x.stdin = x.mark + "\n"
		return x
	}
	if f.Sends != nil {
		x.words, x.sent = []string{x.name}, f.Sends["true"]
		return x
	}
	if len(f.Choices) > 0 {
		choice := f.Choices[len(f.Choices)-1]
		x.words, x.sent = []string{x.name, choice}, choice
		if kind == "int" || kind == "float" {
			x.sent = json.Number(choice)
		}
		return x.unsent()
	}
	text, sent := w.value(t, kind, f.Arg)
	if t != nil && kind == "object" {
		x.lone = lone(w.s.Schema.Types[t.Name()])
	}
	x.words, x.sent = []string{x.name, text}, sent
	switch {
	case f.Stdin != "":
		x.words, x.stdin = []string{x.name}, text+"\n"
	case f.File, f.Secret:
		file := filepath.Join(w.files, "f"+strconv.Itoa(w.marks))
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			w.t.Fatal(err)
		}
		if x.words[1] = file; !f.File {
			x.words[1] = "@" + file
		}
	case kind == "bool":
		x.words = []string{x.name}
	}
	return x.unsent()
}

// unsent is a flag of a command written in Go, which names no argument: its
// value is looked for everywhere.
func (x typed) unsent() typed {
	if x.arg == "" {
		x.mark = fmt.Sprint(x.sent)
		x.sent = nil
	}
	return x
}

// value is a value of a type with the running mark: as text for a flag, and as
// the request has it. t may be nil for a flag of the app's own.
func (w *sweeper) value(t *ast.Type, kind, path string) (string, any) {
	n := w.marks
	switch kind {
	case "int":
		return strconv.Itoa(40 + n), json.Number(strconv.Itoa(40 + n))
	case "float":
		return strconv.Itoa(40+n) + ".25", json.Number(strconv.Itoa(40+n) + ".25")
	case "bool":
		return "true", true
	case "time":
		text := fmt.Sprintf("2031-02-03T04:%02d:%02dZ", n/60, n%60)
		return text, text
	case "date":
		text := fmt.Sprintf("20%02d-02-03", 30+n%60)
		return text, text
	case "duration":
		return strconv.Itoa(n+60) + "s", strconv.Itoa(n + 60)
	case "object", "json":
		if t == nil {
			break
		}
		for t.Elem != nil && kind == "object" {
			t = t.Elem // one flag per object of a list
		}
		v := w.json(t, path, 0)
		b, _ := json.Marshal(v)
		return string(b), v
	}
	return "swept" + strconv.Itoa(n), "swept" + strconv.Itoa(n)
}

// json is a value of an input type: what it must hold, and one field more.
func (w *sweeper) json(t *ast.Type, path string, depth int) any {
	if t.Elem != nil {
		return []any{w.json(t.Elem, path, depth+1)}
	}
	d := w.s.Schema.Types[t.Name()]
	switch d.Kind {
	case ast.Enum:
		return d.EnumValues[len(d.EnumValues)-1].Name
	case ast.InputObject:
		out, more := map[string]any{}, true
		for _, f := range d.Fields {
			at := path + "." + f.Name
			if slices.Contains(w.c.Filled, at) || w.hidden(path, at) {
				continue
			}
			need := f.Type.NonNull && f.DefaultValue == nil
			simple := f.Type.Elem == nil && w.s.Schema.Types[f.Type.Name()].Kind == ast.Scalar
			if need || lone(d) && more && simple && depth < 3 {
				out[f.Name] = w.json(f.Type, at, depth+1)
				more = more && need
			}
		}
		return out
	}
	kind := w.s.Kinds[t.Name()]
	switch t.Name() {
	case "Int":
		kind = "int"
	case "Float":
		kind = "float"
	case "Boolean":
		kind = "bool"
	}
	if kind == "json" {
		return map[string]any{"swept": json.Number(strconv.Itoa(w.marks))}
	}
	_, v := w.value(nil, kind, path)
	return v
}

// lone is whether an input object needs no field.
func lone(d *ast.Definition) bool {
	return !slices.ContainsFunc(d.Fields, func(f *ast.FieldDefinition) bool { return f.Type.NonNull && f.DefaultValue == nil })
}

// hidden is whether a field has no flag though its neighbours have: a hook
// writes it, or took its flag away.
func (w *sweeper) hidden(object, field string) bool {
	neighbours := false
	for _, f := range w.c.Flags {
		if f.Arg == field || strings.HasPrefix(f.Arg, field+".") {
			return false
		}
		neighbours = neighbours || strings.HasPrefix(f.Arg, object+".")
	}
	return neighbours && !w.positional(field)
}

func (w *sweeper) positional(arg string) bool {
	for _, p := range w.c.Positional {
		if p.Arg == arg && arg != "" {
			return true
		}
	}
	return false
}

// typeOf is the type of an argument's path, and whether it must be given.
func (w *sweeper) typeOf(path string) (*ast.Type, bool) {
	var root *ast.Definition
	if root = w.s.Schema.Query; w.c.Kind == "mutation" {
		root = w.s.Schema.Mutation
	}
	if root == nil || path == "" || root.Fields.ForName(w.c.Operation) == nil {
		return nil, false
	}
	names := strings.Split(path, ".")
	a := root.Fields.ForName(w.c.Operation).Arguments.ForName(names[0])
	if a == nil {
		return nil, false
	}
	t, must := a.Type, a.Type.NonNull && a.DefaultValue == nil
	for _, name := range names[1:] {
		f := w.s.Schema.Types[t.Name()].Fields.ForName(name)
		if f == nil {
			return nil, false
		}
		t, must = f.Type, f.Type.NonNull && f.DefaultValue == nil
	}
	return t, must
}

// missing is a message that names what else the line must have.
var missing = regexp.MustCompile(`missing|not set|pass --|no terminal to ask for`)

// unused names a flag of the app's root that the command does not use.
var unused = regexp.MustCompile(`does not use (--[\w-]+)`)

// repaired adds to x what the refusals of its run say is missing.
func (w *sweeper) repaired(x typed, run func(x typed) outcome) typed {
	for range 8 {
		o := run(x)
		if o.r.Code == 10 && !w.asks {
			w.asks, w.seen = true, map[string]outcome{} // the app's own Go asks
			continue
		}
		if m := unused.FindStringSubmatch(o.r.Stderr); o.r.Code == 2 && m != nil && m[1] != x.name && !slices.Contains(x.drops, m[1]) {
			x.drops = append(slices.Clip(x.drops), m[1]) // the app needed it for what x now gives
			continue
		}
		if o.r.Code != 2 || !missing.MatchString(o.r.Stderr) {
			break
		}
		more := w.named(o.r.Stderr, append([]typed{x}, slices.Concat(x.needs, w.base)...))
		if more.name == "" {
			break
		}
		if inner := strings.HasSuffix(more.name, "-json"); inner && strings.HasPrefix(x.arg, more.arg+".") {
			break
		}
		x.needs = append(slices.Clip(x.needs), more)
	}
	return x
}

var flagOrPath = regexp.MustCompile(`--[a-zA-Z0-9][\w-]*|[a-zA-Z_]\w*(?:\.\w+)+|\w+ is not set`)

// named is the first flag a message names, by its name or its argument, that is
// not in have.
func (w *sweeper) named(message string, have []typed) typed {
	for _, word := range flagOrPath.FindAllString(message, -1) {
		word = strings.TrimSuffix(word, " is not set")
		if slices.ContainsFunc(have, func(x typed) bool { return x.name == word || x.arg == word }) {
			continue
		}
		for _, f := range w.c.Flags {
			if "--"+f.Flag == word || f.Arg == word {
				return w.flag(f)
			}
		}
		for _, f := range w.s.RootFlags {
			if "--"+f == word {
				w.marks++
				return typed{name: word, words: []string{word, "swept" + strconv.Itoa(w.marks)}}
			}
		}
	}
	if strings.Contains(message, "no terminal to ask for") {
		for _, f := range w.c.Flags {
			if x := w.flag(f); strings.HasSuffix(f.Flag, "-stdin") && !slices.ContainsFunc(have, func(h typed) bool { return h.name == x.name }) {
				return x
			}
		}
	}
	return typed{}
}

// required is what a line needs, or once a field of the object above is given.
func (w *sweeper) required(object string, have []typed) []typed {
	out := have
	for _, p := range w.c.Positional {
		if object != "" || !p.Required {
			continue
		}
		w.marks++
		t, _ := w.typeOf(p.Arg)
		kind, file := "string", ""
		for _, f := range w.c.Flags {
			if f.Arg == p.Arg && p.Arg != "" {
				if kind = f.Kind; f.File {
					file = w.flag(f).words[1] // the word names a file, too
				}
			}
		}
		text, _ := w.value(t, kind, p.Arg)
		text = cmp.Or(file, text)
		if t != nil && w.s.Schema.Types[t.Name()].Kind == ast.Enum {
			text = w.s.Schema.Types[t.Name()].EnumValues[0].Name
		}
		out = append(out, typed{name: p.Word, arg: p.Arg, words: []string{text}, flag: p.Flag})
	}
	for _, f := range w.c.Flags {
		inside := object == "" || strings.HasPrefix(f.Arg, object+".") && !strings.Contains(f.Arg[len(object)+1:], ".")
		if !inside || w.positional(f.Arg) || slices.ContainsFunc(out, func(x typed) bool { return x.arg == f.Arg && f.Arg != "" }) {
			continue
		}
		_, must := w.typeOf(f.Arg)
		if f.Required || f.RequiredWithoutTerminal || object != "" && must && f.Kind != "object" {
			out = append(out, w.flag(f))
		}
	}
	return out
}
