package commandspec

import (
	"regexp"
	"slices"
	"strings"
)

// What the flag of a value takes. It is the flag of an argument, given under
// another name, so everything here ends in the argument's own notes
// (takesNotes): help, describe, llms.txt and shell completion say of
// --region what they say of the enum argument it fills.

// FilledBy are the arguments of c that the value called name fills itself.
func (c *Command) FilledBy(name string) []*Arg {
	var out []*Arg
	for _, a := range c.Args {
		if a.Source != nil && a.Source.Value == name {
			out = append(out, a)
		}
	}
	return out
}

// declaredVar is a variable in a document's head: "$region: Region!".
var declaredVar = regexp.MustCompile(`\$([A-Za-z_]\w*)\s*:\s*(\w+)`)

// lookupReaders are the single values that the lookups of c take from the
// value called name, as arguments of their variables' types: a text one that a
// flag reads as a word. A page asks this of every command, so the head is
// matched, not parsed.
func (l *List) lookupReaders(c *Command, name string) []*Arg {
	var docs []string
	for _, a := range c.Args {
		if a.Source != nil && l.Arguments[a.Source.Resolve] != nil && l.Arguments[a.Source.Resolve].Resolve != nil {
			docs = append(docs, l.Arguments[a.Source.Resolve].Resolve.Query)
		}
	}
	for _, n := range c.Values {
		if v := l.Values[n]; v != nil && v.Fallback != nil && v.Default == nil {
			docs = append(docs, v.Fallback.Query)
		}
	}
	var out []*Arg
	for _, doc := range docs {
		for _, m := range declaredVar.FindAllStringSubmatch(doc, -1) {
			if m[1] != name {
				continue
			}
			a := &Arg{Name: name, Type: m[2], Kind: ScalarKind(m[2])}
			if a.Kind == "" {
				if t := l.TypeNamed(m[2]); t != nil {
					a.Kind, a.Choices = t.Kind, t.Choices
				}
			}
			if a.Kind != "" && a.Kind != ArgJSON && a.Kind != ArgObject {
				out = append(out, a)
			}
		}
	}
	return out
}

// ScalarKind is how a value of one of GraphQL's own scalars is read, "" for
// any other type.
func ScalarKind(typ string) string {
	return map[string]string{"String": ArgString, "ID": ArgString, "Int": ArgInt, "Float": ArgFloat, "Boolean": ArgBool}[typ]
}

// ValueTakes is what the flag of the value called name takes on c, as the
// argument whose flag would take just that; nil where nothing the list knows
// of reads it (a custom command's Go code may). A text goes to every argument
// the value fills and to the lookups that read it, so for several it is the
// narrowest of them, with the Choices all of them take: none, but not nil,
// where no text fits every argument.
func ValueTakes(l *List, c *Command, name string) *Arg {
	var filled []*Arg
	word := true // one word, read by each as it is typed
	for _, a := range c.FilledBy(name) {
		filled = append(filled, a.AsValue())
		word = word && !a.List && !a.File && a.Kind != ArgJSON && a.Kind != ArgObject
	}
	if word {
		if looked := l.lookupReaders(c, name); looked != nil {
			if t := takenByAll(l, append(slices.Clone(filled), looked...)); !noText(t) {
				if filled != nil {
					t.Type = takenByAll(l, filled).Type
				}
				return t
			}
		}
	}
	return takenByAll(l, filled)
}

// noText reports whether t takes no text at all.
func noText(t *Arg) bool { return t != nil && t.Choices != nil && len(t.Choices) == 0 }

// trueFalse are the texts of a Boolean where no switch gives it.
var trueFalse = []string{"true", "false"}

// takenByAll is what all of args take (ValueTakes), nil for none of them.
func takenByAll(l *List, args []*Arg) *Arg {
	if len(args) == 0 {
		return nil
	}
	parts := make([]*Arg, len(args))
	for i, a := range args {
		p := *a
		if p.Kind == ArgBool && (!p.List || len(args) > 1) {
			p.Kind, p.Choices = ArgString, trueFalse // no switch: the word is given
		}
		parts[i] = &p
	}
	out := *slices.MaxFunc(parts, func(x, y *Arg) int { return narrowness(x) - narrowness(y) })
	typ := strings.TrimSuffix(out.Type, "!")
	for _, p := range parts {
		out.File = out.File || p.File
		out.List = out.List && p.List
		if strings.TrimSuffix(p.Type, "!") != typ {
			out.Type = ""
		}
	}
	if len(parts) > 1 {
		out.Choices = commonChoices(l, parts)
	} else if len(out.Choices) == 0 {
		out.Choices = nil // a list made by hand may have an empty one
	}
	// Its own flag, place and default are the value's.
	out.Source, out.Default, out.SendDefault = nil, nil, false
	out.Positional, out.Variadic, out.HiddenFlag = 0, false, false
	return &out
}

// commonChoices are the Choices that every one of args takes, nil where none
// of them has Choices or a kind that shares no text with another's.
func commonChoices(l *List, args []*Arg) []string {
	var best []string
	for _, a := range args {
		var fit []string
		for _, s := range a.Choices {
			if !slices.ContainsFunc(args, func(o *Arg) bool { return !TextFits(l, o, s) }) {
				fit = append(fit, s)
			}
		}
		if len(fit) > len(best) {
			best = fit
		}
	}
	limited := func(a *Arg) bool { return len(a.Choices) > 0 }
	if best == nil && (slices.ContainsFunc(args, limited) || l.kindsClash(args)) {
		return []string{}
	}
	return best
}

// narrowness orders arguments by how few texts they take. A text that fits
// the narrower of two kinds fits the other too, but for kindsClash.
func narrowness(a *Arg) int {
	if len(a.Choices) > 0 {
		return len(narrowKinds) + 1
	}
	return slices.Index(narrowKinds, a.Kind) + 1
}

var narrowKinds = []string{ArgString, ArgJSON, ArgObject, ArgDate, ArgTime, ArgFloat, ArgInt}

// kindsClash reports whether two of the arguments read kinds that share no
// text: a number, a time and an object, or a time and any JSON.
func (l *List) kindsClash(args []*Arg) bool {
	has := func(kinds ...string) bool {
		return slices.ContainsFunc(args, func(a *Arg) bool { return slices.Contains(kinds, a.Kind) })
	}
	object := has(ArgObject) || slices.ContainsFunc(args, l.ObjectItems)
	number, day := has(ArgInt, ArgFloat), has(ArgTime, ArgDate)
	return number && day || number && object || day && (object || has(ArgJSON))
}

// NothingFits reports whether the value called name fills arguments of c that
// take no text in common: its flag is then always refused.
func NothingFits(l *List, c *Command, name string) bool { return noText(ValueTakes(l, c, name)) }

// FilledNames are the arguments of c that a value fills: "from and to".
func FilledNames(c *Command, name string) string {
	var names []string
	for _, a := range c.FilledBy(name) {
		names = append(names, a.Name)
	}
	return joinAnd(names)
}

// ValueJSONForm is JSONForm of a value's flag (t is its ValueTakes), which
// gives a list of JSON whole.
func ValueJSONForm(l *List, t *Arg) string {
	switch {
	case l.ObjectItems(t):
		return "an object or a list of them"
	case t.List && t.Kind == ArgJSON:
		return "one item or the whole list"
	}
	return ""
}

// ValueTakesNotes are the notes of an argument's own flag on what it takes,
// for the flag of a value on c.
func ValueTakesNotes(l *List, c *Command, name string) []string {
	t := ValueTakes(l, c, name)
	if t == nil {
		return nil
	}
	if noText(t) {
		return []string{"no text fits " + FilledNames(c, name) + " at once"}
	}
	var notes []string
	for _, a := range c.FilledBy(name) {
		for _, n := range needsNotes(l, a) {
			if !slices.Contains(notes, n) {
				notes = append(notes, n)
			}
		}
	}
	return append(notes, takesNotes(l, t, ValueListForm(l, c, name), ValueJSONForm(l, t), "")...)
}

// ShownFlag is the flag of c that help shows for argument a: its own, else
// that of the value that fills it; "" for none.
func (l *List) ShownFlag(c *Command, a *Arg) string {
	switch {
	case a.Flag != "" && !a.HiddenFlag && a.Secret:
		return a.Flag + "-stdin"
	case a.Flag != "" && !a.HiddenFlag:
		return a.Flag
	case a.Source != nil:
		return l.valueFlag(c, a.Source.Value)
	}
	return ""
}

// kindWord is the kind of what a flag takes for llms.txt, "" where the note on
// its JSON says it.
func kindWord(a *Arg) string {
	kind := a.FlagKind()
	switch {
	case a.List && !a.Switch():
		return "list of " + kind
	case kind == ArgObject || kind == ArgJSON:
		return ""
	}
	return kind
}

// valueWords is what a value's flag takes on c for llms.txt: its kind but
// plain text, then its notes.
func valueWords(l *List, c *Command, name string) string {
	t := ValueTakes(l, c, name)
	if t == nil {
		return ""
	}
	notes := ValueTakesNotes(l, c, name)
	if kind := kindWord(t); kind != ArgString && kind != "" && !noText(t) {
		notes = append([]string{kind}, notes...)
	}
	return strings.Join(notes, ", ")
}

// sharedWords are the valueWords of each value whose flag takes the same on
// every visible command: llms.txt says them once, with the value.
func (l *List) sharedWords() map[string]string {
	out, differs := map[string]string{}, map[string]bool{}
	for _, c := range l.Commands {
		for _, name := range c.Values {
			if c.Hidden || l.valueFlag(c, name) == "" || ValueTakes(l, c, name) == nil {
				continue
			}
			words := valueWords(l, c, name)
			if was, seen := out[name]; seen && was != words {
				differs[name] = true
			}
			out[name] = words
		}
	}
	for name := range differs {
		delete(out, name)
	}
	return out
}
