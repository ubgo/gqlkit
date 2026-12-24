package commandspec

import (
	"fmt"
	"slices"
	"strings"
)

// Usage is name with what a command takes by position after it: "show ID",
// "card ORDER_ID [ARGS...]", "exec [-- ARGS...]". A positional is shown
// by its upper-case name (EnvName), an argument's and a custom command's
// alike, in the order the runner takes them (PositionalArgs). The help and
// llms.txt print the same line.
func Usage(name string, c *Command) string {
	for _, a := range PositionalArgs(c) {
		name += " " + EnvName(a.Name)
		if a.Variadic {
			name += "..."
		}
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			name += " " + EnvName(p)
		}
		switch {
		case c.Custom.Passthrough:
			name += " [-- ARGS...]"
		case c.Custom.MoreArgs:
			name += " [ARGS...]"
		}
	}
	return name
}

// PositionalArgs are a command's arguments taken by position, in the
// order the runner takes them (Arg.Positional), which may differ from the
// schema's order of the arguments. The runner, its completion, the help
// usage line, describe and llms.txt all read this order.
func PositionalArgs(c *Command) []*Arg {
	var out []*Arg
	for _, a := range c.Args {
		if a.Positional > 0 {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(x, y *Arg) int { return x.Positional - y.Positional })
	return out
}

// FormatFlag is a command's own output format flag (Output.FormatFlag) as
// the runner mounts it: its name, short form and the formats it takes.
type FormatFlag struct {
	Name, Short string
	// Formats are the names it takes, the command's formats
	// (FormatNames): help, describe and llms.txt list them and shell
	// completion offers them.
	Formats []string
}

// Doc is the flag's help, which describe and llms.txt print too.
func (f FormatFlag) Doc() string {
	return "output format: one of " + strings.Join(f.Formats, "|")
}

// CommandFormatFlag is the command's own format flag; ok is false when it
// has none (no Output.FormatFlag, or a new custom command, which mounts
// only its own Custom.Flags). The runner mounts it from this, and help,
// describe, llms.txt and completion read it.
func CommandFormatFlag(l *List, c *Command) (FormatFlag, bool) {
	if c.Output == nil || c.Output.FormatFlag == "" || c.Custom != nil && c.Custom.Mode == ModeAdd {
		return FormatFlag{}, false
	}
	return FormatFlag{Name: c.Output.FormatFlag, Short: c.Output.FormatShort, Formats: FormatNames(l, c)}, true
}

// ArgNotes is what a person must know to give an argument, beside its
// description: that a secret's --<flag>-stdin is a switch whose value
// comes on stdin, that it is required (a whole-object flag: it or its
// field flags; a secret: without a terminal, as a terminal asks for it;
// a field of an optional object: once the object is given), the fields
// only its JSON gives and when (NeedsOf), what a switch sends, its
// choices (the values inside a list of lists: itemsNote), its default,
// and how a file or JSON is given. The help and llms.txt print the same
// notes.
func ArgNotes(l *List, a *Arg) []string { return CommandArgNotes(l, commandOf(l, a), a) }

// CommandArgNotes is ArgNotes for a caller that knows the argument's
// command, which a is (or is a copy of one) of: finding it for each flag of
// a big list takes time.
func CommandArgNotes(l *List, c *Command, a *Arg) []string {
	var notes []string
	if a.Secret {
		notes = append(notes, "no value: pipe the "+StdinValue(a)+" on stdin")
	}
	notes = append(appendNotes(notes, requiredNotes(l, c, a)...), needsNotes(l, a)...)
	defaults := LeftOut(l, c, a)
	if a.Switch() && !a.Secret {
		// A switch takes no word: the argument's choices, file and forms
		// are not what the person gives.
		return appendNotes(notes, switchNote(a, defaults), defaultNote(l, c, a, defaults))
	}
	return append(notes, takesNotes(l, a, ListForm(l, a), JSONForm(l, a), defaultNote(l, c, a, defaults))...)
}

// takesNotes say what a flag that is no switch takes, one function for an
// argument's own flag and for that of a value filling it (ValueTakesNotes):
// its choices, how its list and its JSON are given (listForm, jsonForm), its
// default, and that it names a file, or takes a time or JSON.
func takesNotes(l *List, a *Arg, listForm, jsonForm, byDefault string) []string {
	var notes []string
	if len(a.Choices) > 0 {
		notes = append(notes, ChoicesNote(a.Choices))
	}
	notes = appendNotes(notes, itemsNote(a), listForm, byDefault)
	if a.File {
		notes = append(notes, "a file path, or - for stdin")
	}
	if a.Kind == ArgTime || a.Kind == ArgDate {
		notes = append(notes, TimeForms(l, a.Kind))
	}
	switch {
	case a.Secret:
		// The stdin note names the value.
	case a.Kind == ArgObject || a.Kind == ArgJSON:
		text := "JSON"
		if jsonForm != "" {
			text += ": " + jsonForm
		}
		if ref := OrDefault(l.Flags.FileRef, ""); ref != "" {
			notes = append(notes, text+", "+ref+"file or -")
		} else {
			notes = append(notes, text+", or - for stdin")
		}
	}
	if f := SecretFields(l, a); len(f) > 0 {
		notes = append(notes, "inline JSON may not hold "+strings.Join(f, ", ")+": give it with - or a file")
	}
	return notes
}

// ObjectItems reports whether an argument is a list of input objects. Its
// flag takes one object or a JSON list of them each time, since a list can
// be no object: a list of lists, or of a scalar that is any JSON, takes one
// item each time.
func (l *List) ObjectItems(a *Arg) bool {
	return a.List && a.Kind == ArgJSON && a.Items == nil && strings.LastIndex(a.Type, "[") <= 0 && l.Inputs[NamedType(a.Type)] != nil
}

// JSONForm says what the JSON of a list argument is each time its flag is
// given; "" for an argument that is no list of JSON.
func JSONForm(l *List, a *Arg) string {
	switch {
	case l.ObjectItems(a):
		return "an object or a list of them"
	case a.List && a.Kind == ArgJSON:
		return "one item"
	}
	return ""
}

// itemsNote says what the innermost values of a list of lists are, which
// its kind (json) does not: "each value one of LOW|HIGH", "each value int".
func itemsNote(a *Arg) string {
	switch {
	case a.Items == nil:
		return ""
	case len(a.Items.Choices) > 0:
		return "each value " + ChoicesNote(a.Items.Choices)
	}
	return "each value " + a.Items.Kind
}

// requiredNotes say when an argument must be given and by which ways:
// none for one that never must and has one way.
func requiredNotes(l *List, c *Command, a *Arg) []string {
	word := ""
	if a.Positional > 0 && a.Flag != "" {
		word = "the word " + EnvName(a.Name)
		if a.Variadic {
			word = "the words " + EnvName(a.Name) + "..."
		}
	}
	when, needed, unlessApp := FlagNeeded(l, c, a)
	if !needed {
		if word != "" {
			return []string{"or " + word}
		}
		return nil
	}
	if a.Secret && a.Source == nil && when == "" {
		return []string{"required without a terminal", "a terminal asks for it"}
	}
	note, ways := "required", ""
	if when != "" {
		note += " when " + when + " is given"
	}
	switch {
	case a.Kind == ArgObject && a.Field == "" && l.ownFieldFlags(c, a):
		ways = ": this flag or its field flags"
	case word != "":
		ways = ": " + word + " or this flag"
	}
	if note += ways; unlessApp {
		if note += " unless "; ways != "" || when != "" {
			note = strings.TrimSuffix(note, " unless ") + ", unless "
		}
		note += strings.Join(append([]string{"the app's settings"}, l.fillerFlags(c, a)...), " or ") + " give it"
	}
	return []string{note}
}

// ownFieldFlags reports whether a field of a whole object has a flag or a
// word of its own, beside what values and lookups fill (HasFieldFlags).
func (l *List) ownFieldFlags(c *Command, whole *Arg) bool {
	return c != nil && slices.ContainsFunc(c.Args, func(f *Arg) bool {
		return f.Var == whole.Var && f.Field != "" && (f.Flag != "" || f.Positional > 0)
	})
}

// appendNotes adds the notes that are not empty.
func appendNotes(notes []string, more ...string) []string {
	for _, n := range more {
		if n != "" {
			notes = append(notes, n)
		}
	}
	return notes
}

// SecretFields are the secret fields of a whole-object argument (paths
// inside the object: "password", "creds.token") that its inline JSON may
// not hold; nil for any other argument, and for a whole object that is
// secret itself (it has no inline form).
func SecretFields(l *List, whole *Arg) []string {
	if whole.Kind != ArgObject || whole.Field != "" || whole.Secret {
		return nil
	}
	var out []string
	for _, c := range l.Commands {
		if !slices.Contains(c.Args, whole) {
			continue
		}
		for _, a := range c.Args {
			if a.Var == whole.Var && a.Field != "" && a.Secret {
				out = append(out, a.Field)
			}
		}
	}
	return out
}

// StdinValue names what a secret's --<flag>-stdin reads: "text", "JSON",
// "JSON list" or "JSON object".
func StdinValue(a *Arg) string {
	switch a.Kind {
	case ArgObject:
		return "JSON object"
	case ArgJSON:
		if a.List {
			return "JSON list"
		}
		return "JSON"
	}
	return "text"
}

// TimeForms says which forms a time or date flag takes, for help,
// describe and llms.txt: RFC 3339 or a day, and with
// List.Flags.Time.Relative an age back ("7d") or ahead ("+7d").
func TimeForms(l *List, kind string) string {
	forms := "RFC 3339, or YYYY-MM-DD (UTC midnight)"
	if kind == ArgDate {
		forms = "YYYY-MM-DD, or RFC 3339 (its day)"
	}
	if IsTrue(l.Flags.Time.Relative) {
		forms += ", or an age: 7d (a week ago), +7d (a week ahead), units s, m, h, d, w"
	}
	return forms
}

// MaxChoicesShown caps the values a "one of" note of help and llms.txt,
// and a refused value's error line, names inline; the rest are counted
// (shell completion and describe --json list them all).
const MaxChoicesShown = 12

// ChoicesMore is what a capped list of choices says of the rest, after
// their count.
const ChoicesMore = "more; shell completion or describe --json lists them all"

// ShownChoices are the choices named inline (at most MaxChoicesShown) and
// how many more there are.
func ShownChoices(choices []string) (shown []string, more int) {
	if len(choices) <= MaxChoicesShown {
		return choices, 0
	}
	return choices[:MaxChoicesShown], len(choices) - MaxChoicesShown
}

// ChoicesNote is the "one of A|B|C" note of an enum argument or a custom
// flag with Choices, capped: "one of A|B|... (588 more; shell completion
// or describe --json lists them all)".
func ChoicesNote(choices []string) string {
	shown, more := ShownChoices(choices)
	if more == 0 {
		return "one of " + strings.Join(shown, "|")
	}
	return fmt.Sprintf("one of %s|... (%d %s)", strings.Join(shown, "|"), more, ChoicesMore)
}

// CustomFlagNotes are a custom flag's notes for help, describe and
// llms.txt: required, how a list is given, its choices, a duration's forms.
func CustomFlagNotes(l *List, c *Command, name string) []string {
	f := c.Custom.Flags[name]
	var notes []string
	if f.Required {
		notes = append(notes, "required")
	}
	notes = appendNotes(notes, CustomListForm(l, c, name))
	if len(f.Choices) > 0 {
		notes = append(notes, ChoicesNote(f.Choices))
	}
	if f.Type == CustomFlagDuration {
		notes = append(notes, "90m, 1h30m, 7d or 2w")
	}
	return notes
}
