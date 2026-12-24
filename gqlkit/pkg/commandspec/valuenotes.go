package commandspec

import (
	"slices"
	"strconv"
	"strings"
)

// This file is what help, describe and llms.txt say of a value and its
// flag, read from one place as an argument's notes are (ArgNotes).

// ValueNeeded reports whether every run of c needs the value: it fills a
// required argument, itself or through a lookup, and the list gives it no
// default and no lookup of its own, so without its flag only the app's
// settings (Options.Value) can give it. orFlags are the flags of the
// arguments it fills that have one: giving that instead does too.
func ValueNeeded(l *List, c *Command, name string) (needed bool, orFlags []string) {
	v := l.Values[name]
	if v == nil || v.Default != nil || v.Fallback != nil {
		return false, nil
	}
	for _, a := range c.Args {
		if !a.Required || a.Source == nil {
			continue
		}
		b := l.Arguments[a.Source.Resolve]
		if a.Source.Value != name && (b == nil || b.Resolve == nil || !slices.Contains(b.Resolve.Uses, name)) {
			continue
		}
		if a.Flag == "" {
			return true, nil
		}
		needed, orFlags = true, append(orFlags, a.Flag)
	}
	return needed, orFlags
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
	switch needed, orFlags := ValueNeeded(l, c, name); {
	case needed && len(orFlags) > 0:
		return []string{"required unless the app's settings or the flag of what it fills give it"}
	case needed:
		return []string{"required unless the app's settings give it"}
	}
	return nil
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
