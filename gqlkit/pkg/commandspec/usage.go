package commandspec

import "strings"

// Usage is name with what a command takes by position after it: "show ID",
// "exec [-- ARGS...]". The help and llms.txt print the same line.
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
			name += " " + p
		}
		if c.Custom.Passthrough {
			name += " [-- ARGS...]"
		}
	}
	return name
}

// ArgNotes is what a person must know to give an argument, beside its
// description: that it is required (a whole-object flag: it or its field
// flags), the fields only its JSON gives (Needs), its choices, and how a
// file or JSON is given. The help and llms.txt print the same notes.
func ArgNotes(l *List, a *Arg) []string {
	var notes []string
	word := ""
	if a.Positional > 0 && a.Flag != "" {
		word = "the word " + EnvName(a.Name)
		if a.Variadic {
			word = "the words " + EnvName(a.Name) + "..."
		}
	}
	switch {
	case a.Needed() && a.Kind == ArgObject && !a.Secret:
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
	case (a.Kind == ArgObject || a.Kind == ArgJSON) && a.Secret:
		notes = append(notes, "JSON")
	case a.Kind == ArgObject || a.Kind == ArgJSON:
		if ref := OrDefault(l.Flags.FileRef, ""); ref != "" {
			notes = append(notes, "JSON, "+ref+"file or -")
		} else {
			notes = append(notes, "JSON, or - for stdin")
		}
	}
	return notes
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
