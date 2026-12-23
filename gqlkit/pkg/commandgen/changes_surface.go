package commandgen

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// surface is what a command line of one command is made of: the words it
// takes by position, what each word and flag takes (spelled as typed), its
// short forms and its paging.
type surface struct {
	words  []string
	flags  map[string]flagFacts
	shorts map[string]string // short form -> the flag it stands for
	// runner are the runner's own flags, by their default names.
	runner map[string]string
	// alone are the positional words with no flag beside them.
	alone  map[string]flagFacts
	paging string
}

// flagFacts is what one flag or word takes.
type flagFacts struct {
	needed bool // a run needs it (Arg.Needed, as help marks it)
	typ    string
	enum   bool
	how    string // how its value is given: a switch, a file, or ""
	values []string
	def    string // its default as JSON, "" for none
}

// factsOf reads an argument's flagFacts.
func factsOf(a *commandspec.Arg) flagFacts {
	f := flagFacts{needed: a.Needed(), typ: a.Type, enum: a.Kind == commandspec.ArgEnum, values: a.Choices}
	switch {
	case a.Switch():
		f.how, f.values = "a switch", nil
	case a.File:
		f.how = "a file's name"
	}
	if v, ok := a.FlagDefault(); ok {
		f.def = jsonOf(v)
	} else if v := a.LeftOut(); v != nil {
		f.def = jsonOf(v)
	}
	return f
}

func jsonOf(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// commandSurface reads a command's surface: a flag as typed (a secret's
// --<flag>-stdin), its values' flags, its own and the runner's; a
// positional word with a flag is in flags, else in alone.
func commandSurface(l *commandspec.List, c *commandspec.Command, mount commandspec.MountInput) surface {
	s := surface{flags: map[string]flagFacts{}, shorts: map[string]string{}, runner: map[string]string{}, alone: map[string]flagFacts{}}
	flag := func(name, short string, f flagFacts) {
		s.flags["--"+name] = f
		if short != "" {
			s.shorts["-"+short] = "--" + name
		}
	}
	for _, a := range commandspec.PositionalArgs(c) {
		w := commandspec.EnvName(a.Name)
		if a.Variadic {
			w += "..."
		}
		s.words = append(s.words, w)
	}
	for _, name := range c.Values {
		if v := l.Values[name]; v != nil && commandspec.OrDefault(v.Flag, "") != "" {
			f := flagFacts{}
			if v.Default != nil {
				f.def = jsonOf(*v.Default)
			}
			flag(*v.Flag, v.Short, f)
		}
	}
	for _, a := range c.Args {
		switch {
		case a.Flag == "" && a.Positional > 0:
			s.alone[commandspec.EnvName(a.Name)] = factsOf(a)
		case a.Flag == "":
		case a.Secret:
			flag(a.Flag+"-stdin", a.Short, factsOf(a))
		default:
			flag(a.Flag, a.Short, factsOf(a))
		}
	}
	if f, ok := commandspec.CommandFormatFlag(l, c); ok {
		flag(f.Name, f.Short, flagFacts{})
	}
	if c.Custom != nil {
		s.custom(c.Custom, flag)
	}
	mount.List, mount.Command = l, c
	for _, f := range commandspec.MountFlags(mount).Mounted() {
		s.runner[f.Key] = "--" + f.Name
		if f.Short != "" {
			s.shorts["-"+f.Short] = "--" + f.Name
		}
	}
	if c.Paging != nil {
		s.paging = cmp.Or(c.Paging.Style, "paged")
	}
	return s
}

// custom adds the words and flags of a custom command.
func (s *surface) custom(cu *commandspec.CustomSpec, flag func(name, short string, f flagFacts)) {
	for _, p := range cu.Positional {
		s.words = append(s.words, commandspec.EnvName(p))
	}
	for name, f := range cu.Flags {
		if f == nil {
			f = &commandspec.CustomFlag{}
		}
		flag(name, f.Short, flagFacts{needed: f.Required, typ: f.Type, values: f.Choices})
	}
}

// surfaceChanges reports how the words and flags of one command changed.
func surfaceChanges(was, now surface, add addChange) {
	if !slices.Equal(was.words, now.words) {
		add(ChangePositional, "takes %s by position, was %s", wordsText(now.words), wordsText(was.words))
	}
	for flag, prev := range was.flags {
		if f, ok := now.flags[flag]; ok {
			factChanges(flag, prev, f, add)
		} else {
			add(ChangeFlagRemoved, "%s removed", flag)
		}
	}
	for flag, f := range now.flags {
		if _, ok := was.flags[flag]; ok {
			continue
		}
		if f.needed {
			add(ChangeFlagAdded, "%s added, required", flag)
		} else {
			add(ChangeFlagAdded, "%s added", flag)
		}
	}
	for word, f := range now.alone {
		if prev, ok := was.alone[word]; ok {
			factChanges(word, prev, f, add)
		}
	}
	shortChanges(was, now, add)
	runnerChanges(was, now, add)
}

// shortChanges reports a short form that is gone from a flag the command
// still has, or that stands for another flag now.
func shortChanges(was, now surface, add addChange) {
	for short, flag := range was.shorts {
		_, kept := now.flags[flag]
		here := flag // the flag's name now
		for key, f := range was.runner {
			if f == flag {
				here = now.runner[key]
				kept = here != ""
			}
		}
		switch to := now.shorts[short]; {
		case to == "" && kept:
			add(ChangeFlagRemoved, "%s (%s) removed", short, flag)
		case to != "" && to != here:
			add(ChangeFlagRemoved, "%s is now %s, was %s", short, to, flag)
		}
	}
}

// runnerChanges reports the runner's flags a command no longer takes, or
// takes under another name. Those of paging are part of its own line.
func runnerChanges(was, now surface, add addChange) {
	unpaged := was.paging != "" && now.paging == ""
	for key, flag := range was.runner {
		switch to := now.runner[key]; {
		case to == flag, unpaged && (key == commandspec.FlagAll || key == commandspec.FlagLimit):
		case to != "":
			add(ChangeFlagRemoved, "%s is now %s", flag, to)
		default:
			add(ChangeFlagRemoved, "%s removed", flag)
		}
	}
}

// factChanges reports how what one flag, word or field takes changed. A
// type an older list does not give says nothing.
func factChanges(name string, was, now flagFacts, add addChange) {
	if now.needed && !was.needed {
		add(ChangeRequired, "%s is now required", name)
	}
	switch before, after := typeText(was), typeText(now); {
	case before == "" || after == "":
	case was.how != now.how:
		add(ChangeType, "%s takes %s, was %s", name, cmp.Or(now.how, after), cmp.Or(was.how, before))
	case !sameType(was, now):
		add(ChangeType, "%s takes %s, was %s", name, after, before)
	default:
		valueChanges(name, was, now.values, add)
	}
	if was.def != now.def {
		add(ChangeDefault, "%s is %s when left out, was %s", name, cmp.Or(now.def, "not sent"), cmp.Or(was.def, "not sent"))
	}
}

// typeText is a fact's type without the marks that say it is required,
// which are a change of their own.
func typeText(f flagFacts) string { return strings.ReplaceAll(f.typ, "!", "") }

// sameType is whether a value written for one type is read alike for the
// other: the same type, text and ID, or enums (whose values are compared).
func sameType(was, now flagFacts) bool {
	norm := func(f flagFacts) string {
		t := typeText(f)
		name := commandspec.NamedType(t)
		if f.enum {
			return strings.Replace(t, name, "enum", 1)
		}
		if name == "ID" {
			return strings.Replace(t, name, "String", 1)
		}
		return t
	}
	return norm(was) == norm(now)
}

// valueChanges reports the values no longer taken. An enum of an older
// list that does not give its values says nothing.
func valueChanges(name string, was flagFacts, now []string, add addChange) {
	if len(now) == 0 || len(was.values) == 0 && was.enum {
		return
	}
	if len(was.values) == 0 {
		add(ChangeValues, "%s takes only %s", name, someNames(now))
		return
	}
	var gone []string
	for _, v := range was.values {
		if !slices.Contains(now, v) {
			gone = append(gone, v)
		}
	}
	if len(gone) > 0 {
		add(ChangeValues, "%s no longer takes %s", name, someNames(gone))
	}
}

// wordsText is positional words for the summary: `A B`, or none.
func wordsText(words []string) string {
	if len(words) == 0 {
		return "none"
	}
	return "`" + strings.Join(words, " ") + "`"
}
