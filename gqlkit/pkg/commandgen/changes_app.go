package commandgen

import (
	"cmp"
	"maps"
	"slices"
	"strings"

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
	if was, now := e.CodePath, f.CodePath; was != "" && now != "" && was != now {
		set.breaks(ChangeExit, "an error's code is read at `%s`, was `%s`", now, was)
	}
	for _, exit := range sortedKeys(e.Exits) {
		// The code of an error the server gives none.
		if was, now := e.Exits[exit], f.Exits[exit]; now != "" && was != now {
			set.breaks(ChangeExit, "exit %s is called %q, was %q", exit, now, was)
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
	if f, on := appFlags(mount.Flags)[commandspec.FlagShowSecrets]; on && noneSecretNow(old, cur) {
		set.breaks(ChangeFlagRemoved, "the runner's --%s is gone: no field is secret", f.name)
	}
	readingChanges(old, cur, set)
	printingChanges(old, cur, set)
	lookupChanges(old, cur, set)
	bareGroupChanges(old, cur, set)
	builtinChanges(old, cur, set)
}

// noneSecretNow is whether the list had secret fields and has none.
func noneSecretNow(old, cur *commandspec.List) bool {
	return commandspec.HasSecretFields(old) && !commandspec.HasSecretFields(cur)
}

// readingChanges reports the settings of every flag that read a value in
// another way, where some argument of both lists is read so.
func readingChanges(old, cur *commandspec.List, set *changeSet) {
	// Of the values JSON holds too, at any depth.
	readsIn := func(what func(v readValue) bool) bool {
		return slices.ContainsFunc(readValues(old), what) && slices.ContainsFunc(readValues(cur), what)
	}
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
	if off(was.Enums.CaseInsensitive, now.Enums.CaseInsensitive) && (readsIn(hasWords) || customChoices(old) && customChoices(cur)) {
		set.breaks(ChangeValues, "enum values and choices are taken only in the case help shows")
	}
	if off(was.Time.Relative, now.Time.Relative) && readsIn(func(v readValue) bool { return v.kind == commandspec.ArgTime || v.kind == commandspec.ArgDate }) {
		set.breaks(ChangeValues, "times are no longer taken as an age (7d)")
	}
	if a, b := was.FileRef, now.FileRef; a != nil && b != nil && *a != *b && reads(func(_ *commandspec.List, a *commandspec.Arg) bool { return !a.Switch() && !a.File }) {
		fileRefChanged(*a, *b, set)
	}
	for _, typ := range sortedKeys(set.scalars) {
		k := set.scalars[typ]
		set.breaks(ChangeType, "a %s is read as %s, was %s", typ, readText(k.now), readText(k.was))
	}
}

// fileRefChanged tells of another sign for "read this file".
func fileRefChanged(was, now string, set *changeSet) {
	switch {
	case now == "":
		set.breaks(ChangeValues, "a value that starts with %s is no longer read from that file", was)
	case was == "":
		set.breaks(ChangeValues, "a value that starts with %s is read from that file now", now)
	default:
		set.breaks(ChangeValues, "a value is read from a file where it starts with %s, was %s", now, was)
	}
}

// kindPair is how a scalar's values were read and are read now.
type kindPair struct{ was, now string }

// scalarKinds are the custom scalars every flag and field reads another
// way now (Config.Scalars): one line for each, not one a flag.
func scalarKinds(old, cur *commandspec.List) map[string]kindPair {
	kinds := func(l *commandspec.List) map[string]string {
		out := map[string]string{}
		add := func(typ, kind string) {
			typ = commandspec.NamedType(typ)
			if had, ok := out[typ]; ok && had != kind {
				kind = "" // not one kind: each flag's line tells
			}
			out[typ] = kind
		}
		for _, c := range l.Commands {
			for _, a := range c.Args {
				add(a.Type, readKind(a.Kind, a.Type))
			}
		}
		for _, t := range l.Inputs {
			for _, f := range t.Fields {
				add(f.Type, readKind(f.Kind, f.Type))
			}
		}
		return out
	}
	out := map[string]kindPair{}
	was, now := kinds(old), kinds(cur)
	for typ, k := range was {
		if n := now[typ]; k != "" && n != "" && k != n && !slices.Contains(builtinScalars, typ) {
			out[typ] = kindPair{k, n}
		}
	}
	return out
}

// readKind is how a plain value of a type is read, "" for an enum, an
// object and a list of lists, whose types say it.
func readKind(kind, typ string) string {
	if !slices.Contains(commandspec.ScalarKinds, kind) || strings.HasPrefix(typ, "[[") {
		return ""
	}
	return kind
}

func readText(kind string) string {
	switch kind {
	case commandspec.ArgInt:
		return "a whole number"
	case commandspec.ArgFloat:
		return "a number"
	case commandspec.ArgBool:
		return "true or false"
	case commandspec.ArgTime:
		return "a time"
	case commandspec.ArgDate:
		return "a date"
	case commandspec.ArgJSON:
		return "JSON"
	}
	return "text"
}

// lookupChanges reports the values and arguments a query finds that
// another query, or another part of its answer, gives now.
func lookupChanges(old, cur *commandspec.List, set *changeSet) {
	same := func(a, b string) bool {
		return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
	}
	for _, name := range sortedKeys(old.Values) {
		was, now := old.Values[name], cur.Values[name]
		if was == nil || now == nil || was.Fallback == nil || now.Fallback == nil {
			continue
		}
		if a, b := was.Fallback, now.Fallback; !same(a.Query, b.Query) || !same(a.Pick, b.Pick) {
			set.breaks(ChangeDefault, "the value %s is looked up another way", name)
		}
	}
	for _, name := range sortedKeys(old.Arguments) {
		was, now := old.Arguments[name], cur.Arguments[name]
		if was == nil || now == nil || was.Resolve == nil || now.Resolve == nil {
			continue
		}
		if a, b := was.Resolve, now.Resolve; !same(a.Query, b.Query) || !same(a.Pick, b.Pick) || !slices.Equal(a.Uses, b.Uses) {
			set.breaks(ChangeDefault, "%s is looked up another way", name)
		}
	}
}

// bareGroupChanges reports the groups whose name alone runs another
// command, by the verb a bare group runs (List.ListVerb).
func bareGroupChanges(old, cur *commandspec.List, set *changeSet) {
	was, now := cmp.Or(old.ListVerb, commandspec.DefaultQueryList), cmp.Or(cur.ListVerb, commandspec.DefaultQueryList)
	if was == now {
		return
	}
	var gone, other []string
	for _, c := range old.Commands {
		group := parentPath(c.Name)
		switch {
		case group == "" || c.Name != group+" "+was:
		case cur.Command(group+" "+now) != nil:
			other = append(other, group)
		case cur.Command(c.Name) != nil:
			gone = append(gone, group)
		}
	}
	if len(other) > 0 {
		set.breaks(ChangeCommandRemoved, "a group alone runs its %s, was its %s: %s", now, was, someNames(other))
	}
	if len(gone) > 0 {
		set.breaks(ChangeCommandRemoved, "a group alone runs nothing, was its %s: %s", was, someNames(gone))
	}
}

// readValue is one value the runner reads by its kind.
type readValue struct {
	kind    string
	choices []string
}

// hasWords is whether a value is one of some words: an enum's values, or a
// text's Choices.
func hasWords(v readValue) bool {
	return v.kind == commandspec.ArgEnum || v.kind == commandspec.ArgString && len(v.choices) > 0
}

// readValues are the values a command line gives, wherever they stand: a
// flag's or a word's own, an item of a list of lists, and a field of an
// input object at any depth, given as JSON. api graphql reads its
// variables by every type the list knows.
func readValues(l *commandspec.List) []readValue {
	var out []readValue
	entered := map[string]bool{}
	var enter func(typ string)
	enter = func(typ string) {
		name := commandspec.NamedType(typ)
		t := l.Inputs[name]
		if t == nil || entered[name] {
			return
		}
		entered[name] = true
		for _, f := range t.Fields {
			out = append(out, readValue{f.Kind, f.Choices})
			enter(f.Type)
		}
	}
	raw := commandspec.IsTrue(l.Agents.RawAPI)
	for _, c := range l.Commands {
		for _, a := range c.Args {
			if a.Flag == "" && a.Positional == 0 && !raw {
				continue
			}
			out = append(out, readValue{a.Kind, a.Choices})
			if a.Items != nil {
				out = append(out, readValue{a.Items.Kind, a.Items.Choices})
			}
			enter(a.Type)
		}
	}
	if raw {
		for _, name := range sortedKeys(l.Inputs) {
			enter(name)
		}
		for _, name := range sortedKeys(l.Types) {
			out = append(out, readValue{l.Types[name].Kind, l.Types[name].Choices})
		}
	}
	return out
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
	bare.Values = maps.Clone(l.Values)
	bare.Values[name] = &commandspec.Value{}
	needed, _ := commandspec.ValueNeeded(commandspec.FactsOf(&bare, c), name)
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
