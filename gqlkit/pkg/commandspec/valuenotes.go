package commandspec

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// This file is what help, describe and llms.txt say of a value and its
// flag, read from one place as an argument's notes are (ArgNotes).

// ValueNeeded reports whether every run of c needs the value: an argument
// that a run cannot do without is filled by it, itself, through a lookup or
// through another value's, and neither a default nor a lookup gives it, so
// without its flag only the app's settings (Options.Value) can. orFlags are
// the flags of the arguments it fills that have one: giving that instead does
// too.
func ValueNeeded(l *List, c *Command, name string) (needed bool, orFlags []string) {
	for _, a := range c.Args {
		if when, need := SourceNeeded(l, c, a); !need || when != "" || !slices.Contains(l.lacks(a, true), name) {
			continue
		}
		if a.Flag == "" {
			return true, nil
		}
		needed, orFlags = true, append(orFlags, a.Flag)
	}
	return needed, orFlags
}

// ValueRequiredWhen is the optional object that makes c need the value once
// it is given (as RequiredWhen of the field it fills), "" for none.
func ValueRequiredWhen(l *List, c *Command, name string) string {
	for _, a := range c.Args {
		if when, need := SourceNeeded(l, c, a); need && when != "" && slices.Contains(l.lacks(a, true), name) {
			return when
		}
	}
	return ""
}

// ArgDefaults are the arguments of c that take a hook's default where nothing
// gives the value, and that default as their flag would give it.
func ArgDefaults(l *List, c *Command, name string) map[string]any {
	var out map[string]any
	for _, a := range c.Args {
		if a.Secret || a.Source == nil || a.sentDefault() == nil || !slices.Contains(l.lacks(a, true), name) {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[a.Name] = a.Default
	}
	return out
}

// ValueNotes is what a person must know to give a value on c beside its
// description: how a list is given, and what a run without it uses, or that it
// needs one.
func ValueNotes(l *List, c *Command, name string) []string {
	v := l.Values[name]
	if v == nil {
		return nil
	}
	return appendNotes(appendNotes(nil, ValueListForm(l, c, name)), leftOutNotes(l, c, v, name)...)
}

// leftOutNotes say what a run without the value's flag uses.
func leftOutNotes(l *List, c *Command, v *Value, name string) []string {
	if v.Default != nil {
		return []string{"default " + shownValue(*v.Default)}
	}
	if v.Fallback != nil {
		return []string{"looked up when left out"}
	}
	const app = "unless the app's settings"
	var notes []string
	needed, orFlags := ValueNeeded(l, c, name)
	switch when := ValueRequiredWhen(l, c, name); {
	case needed && len(orFlags) > 0:
		notes = append(notes, "required "+app+" or the flag of what it fills give it")
	case needed:
		notes = append(notes, "required "+app+" give it")
	case when != "":
		notes = append(notes, "required when "+when+" is given, "+app+" give it")
	}
	defaults := ArgDefaults(l, c, name)
	for _, arg := range slices.Sorted(maps.Keys(defaults)) {
		notes = append(notes, arg+" is "+shownValue(defaults[arg])+" without it")
	}
	return notes
}

// valueSources is where a value comes from, in the order tried:
// " (--team (-t), a lookup)".
func valueSources(v *Value) string {
	var src []string
	if f := OrDefault(v.Flag, ""); f != "" {
		src = append(src, "--"+f+shortSuffix(v.Short))
	}
	if v.Default != nil {
		src = append(src, "default "+strconv.Quote(*v.Default))
	}
	if v.Fallback != nil {
		src = append(src, "a lookup")
	}
	if len(src) == 0 {
		return " (only from the app's own settings)"
	}
	return " (" + strings.Join(src, ", ") + ")"
}
