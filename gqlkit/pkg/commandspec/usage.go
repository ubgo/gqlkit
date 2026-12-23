package commandspec

import (
	"slices"
	"strings"
)

// Usage is name with what a command takes by position after it: "show ID",
// "card ORDER_ID [ARGS...]", "exec [-- ARGS...]". A positional is shown
// by its upper-case name (EnvName), an argument's and a custom command's
// alike. The help and llms.txt print the same line.
func Usage(name string, c *Command) string {
	for _, a := range c.Args {
		if a.Positional > 0 {
			name += " " + EnvName(a.Name)
			if a.Variadic {
				name += "..."
			}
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

// ArgNotes is what a person must know to give an argument, beside its
// description: that a secret's --<flag>-stdin is a switch whose value
// comes on stdin, that it is required (a whole-object flag: it or its
// field flags; a secret: without a terminal, as a terminal asks for it),
// the fields only its JSON gives (Needs), its choices, and how a file or
// JSON is given. The help and llms.txt print the same notes.
func ArgNotes(l *List, a *Arg) []string {
	var notes []string
	if a.Secret {
		notes = append(notes, "no value: pipe the "+StdinValue(a)+" on stdin")
	}
	word := ""
	if a.Positional > 0 && a.Flag != "" {
		word = "the word " + EnvName(a.Name)
		if a.Variadic {
			word = "the words " + EnvName(a.Name) + "..."
		}
	}
	switch {
	case a.Needed() && a.Secret:
		notes = append(notes, "required without a terminal", "a terminal asks for it")
	case a.Needed() && a.Kind == ArgObject:
		notes = append(notes, "required: this flag or its field flags")
	case a.Needed() && word != "":
		notes = append(notes, "required: "+word+" or this flag")
	case word != "":
		notes = append(notes, "or "+word)
	case a.Needed():
		notes = append(notes, "required")
	}
	if len(a.Needs) > 0 {
		notes = append(notes, "must hold "+strings.Join(a.Needs, ", "))
	}
	if len(a.Choices) > 0 {
		notes = append(notes, "one of "+strings.Join(a.Choices, "|"))
	}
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
		if ref := OrDefault(l.Flags.FileRef, ""); ref != "" {
			notes = append(notes, "JSON, "+ref+"file or -")
		} else {
			notes = append(notes, "JSON, or - for stdin")
		}
	}
	if f := SecretFields(l, a); len(f) > 0 {
		notes = append(notes, "inline JSON may not hold "+strings.Join(f, ", ")+": give it with - or a file")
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

// StdinValue names what a secret's --<flag>-stdin reads: "text", "JSON"
// or "JSON object".
func StdinValue(a *Arg) string {
	switch a.Kind {
	case ArgObject:
		return "JSON object"
	case ArgJSON:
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
		forms += ", or an age: 7d ago, +7d ahead (units s, m, h, d, w)"
	}
	return forms
}

// CustomFlagNotes are a custom flag's notes for help, describe and
// llms.txt: required, its choices, a duration's forms.
func CustomFlagNotes(f *CustomFlag) []string {
	var notes []string
	if f.Required {
		notes = append(notes, "required")
	}
	if len(f.Choices) > 0 {
		notes = append(notes, "one of "+strings.Join(f.Choices, "|"))
	}
	if f.Type == CustomFlagDuration {
		notes = append(notes, "90m, 1h30m, 7d or 2w")
	}
	return notes
}
