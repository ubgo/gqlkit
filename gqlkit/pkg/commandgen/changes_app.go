package commandgen

import (
	"maps"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// appChanges reports what changed for every command: the exit code of an
// error, how values are read, how many items --all reads and the commands
// beside the list's.
func appChanges(old, cur *commandspec.List, mount commandspec.MountInput, set *changeSet) {
	e, f := old.Errors, cur.Errors
	for _, m := range []struct {
		what     string
		was, now map[string]int
	}{{"error code", e.Exact, f.Exact}, {"error code prefix", e.Prefix, f.Prefix}, {"error code part", e.Segment, f.Segment}, {"HTTP status", e.HTTP, f.HTTP}} {
		codes := maps.Clone(m.was)
		if codes == nil {
			codes = map[string]int{}
		}
		maps.Copy(codes, m.now)
		for _, code := range sortedKeys(codes) {
			was, had := m.was[code]
			switch now, has := m.now[code]; {
			case had && has && was != now:
				set.breaks(ChangeExit, "%s %s exits %d, was %d", m.what, code, now, was)
			case !had:
				set.breaks(ChangeExit, "%s %s exits %d, was not set", m.what, code, now)
			case !has:
				set.breaks(ChangeExit, "%s %s has no exit code of its own, was %d", m.what, code, was)
			}
		}
	}
	if was, now := old.Paging.MaxItems, cur.Paging.MaxItems; was != 0 && now != 0 && was != now {
		add := set.keeps
		if now < was {
			add = set.breaks
		}
		if all, on := appFlags(mount.Flags)[commandspec.FlagAll]; on {
			add(ChangePaged, "--%s stops at %d items, was %d", all.name, now, was)
		}
	}
	readingChanges(old, cur, set)
	printingChanges(old.Output, cur.Output, set)
	builtinChanges(old, cur, set)
}

// readingChanges reports the settings of every flag that read a value in
// another way, where some argument of both lists is read so.
func readingChanges(old, cur *commandspec.List, set *changeSet) {
	reads := func(what func(l *commandspec.List, a *commandspec.Arg) bool) bool {
		some := func(l *commandspec.List) bool {
			return slices.ContainsFunc(l.Commands, func(c *commandspec.Command) bool {
				return slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return (a.Flag != "" || a.Positional > 0) && what(l, a) })
			})
		}
		return some(old) && some(cur)
	}
	was, now := old.Flags, cur.Flags
	off := func(was, now *bool) bool { return was != nil && *was && now != nil && !*now }
	if was.Lists.Comma != "" && was.Lists.Comma != now.Lists.Comma && reads(func(_ *commandspec.List, a *commandspec.Arg) bool {
		return a.PlainList() && splitsAt(was.Lists.Comma, a) != splitsAt(now.Lists.Comma, a)
	}) {
		set.breaks(ChangeValues, "commas split the values of %s, was %s", commaText(now.Lists.Comma), commaText(was.Lists.Comma))
	}
	if off(was.Enums.CaseInsensitive, now.Enums.CaseInsensitive) && (reads(hasWords) || customChoices(old) && customChoices(cur)) {
		set.breaks(ChangeValues, "enum values and choices are taken only in the case help shows")
	}
	if off(was.Time.Relative, now.Time.Relative) && reads(func(_ *commandspec.List, a *commandspec.Arg) bool {
		return a.Kind == commandspec.ArgTime || a.Kind == commandspec.ArgDate
	}) {
		set.breaks(ChangeValues, "times are no longer taken as an age (7d)")
	}
}

// hasWords is whether an argument takes one of some words: an enum's
// values, or a text's Choices.
func hasWords(_ *commandspec.List, a *commandspec.Arg) bool {
	return a.Kind == commandspec.ArgEnum || a.Kind == commandspec.ArgString && len(a.Choices) > 0
}

// customChoices is whether a custom command's flag has Choices.
func customChoices(l *commandspec.List) bool {
	return slices.ContainsFunc(l.Commands, func(c *commandspec.Command) bool {
		if c.Custom == nil {
			return false
		}
		for _, f := range c.Custom.Flags {
			if len(f.Choices) > 0 {
				return true
			}
		}
		return false
	})
}

// splitsAt is whether a list flag's values are cut at their commas.
func splitsAt(comma string, a *commandspec.Arg) bool {
	return comma == commandspec.CommaAll || comma == commandspec.CommaEnums && a.Kind == commandspec.ArgEnum
}

func commaText(comma string) string {
	switch comma {
	case commandspec.CommaAll:
		return "every list"
	case commandspec.CommaNone:
		return "no list"
	}
	return "enum lists"
}

// printingChanges reports the settings of every answer a script reads in
// another form.
func printingChanges(was, now commandspec.Output, set *changeSet) {
	for _, s := range []struct {
		was, now *bool
		on, off  string
	}{
		{was.Unwrap, now.Unwrap, "JSON is the root field's value", "JSON has the root field's name around it"},
		{was.ListStream, now.ListStream, "a list in a pipe is one JSON line per item", "a list in a pipe is one JSON array"},
	} {
		if s.was == nil || s.now == nil || *s.was == *s.now {
			continue
		}
		text := s.off
		if *s.now {
			text = s.on
		}
		set.breaks(ChangeFormat, "%s now", text)
	}
}

// builtinChanges reports the built-in commands that are switched off or
// on.
func builtinChanges(old, cur *commandspec.List, set *changeSet) {
	for _, b := range []struct {
		name     string
		was, now *bool
	}{{"describe", old.Agents.Describe, cur.Agents.Describe}, {"api graphql", old.Agents.RawAPI, cur.Agents.RawAPI}} {
		switch {
		case b.was == nil || b.now == nil || *b.was == *b.now:
		case *b.was:
			set.breaks(ChangeCommandRemoved, "%s: removed", b.name)
		default:
			set.keeps(ChangeCommandAdded, "%s: added", b.name)
		}
	}
}

// lookedUp is the default of a value a query finds.
const lookedUp = "looked up"

// valueFacts reads the flagFacts of a value for a command: where a run
// needs it and nothing in the list gives it, a script must.
func valueFacts(l *commandspec.List, c *commandspec.Command, name string) flagFacts {
	v, f := l.Values[name], flagFacts{appFills: true}
	// Whether a run needs it, were nothing in the list to give it.
	bare := *l
	bare.Values = map[string]*commandspec.Value{name: {}}
	needed, _ := commandspec.ValueNeeded(&bare, c, name)
	switch {
	case v.Default != nil:
		f.def = jsonOf(*v.Default)
	case v.Fallback != nil && needed:
		f.def = lookedUp
	case needed:
		f.needed = always
	}
	return f
}
