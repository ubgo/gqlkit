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
	// alone are the positional words with no flag beside them, and the
	// values with none ("the value region").
	alone  map[string]flagFacts
	paging string
}

// factsOf reads an argument's flagFacts.
func factsOf(l *commandspec.List, c *commandspec.Command, a *commandspec.Arg) flagFacts {
	f := flagFacts{
		arg: a.Name, typ: a.Type, enum: a.Kind == commandspec.ArgEnum, values: a.Choices,
		object: a.Kind == commandspec.ArgObject || l.Inputs[commandspec.NamedType(a.Type)] != nil,
		splits: a.PlainList() && l.Flags.Lists.Comma == commandspec.CommaAll,
	}
	switch when := commandspec.RequiredWhen(l, a); {
	case commandspec.AlwaysNeeded(l, a):
		f.needed = always
	case when != "":
		f.needed = need(" when " + when + " is given")
	}
	if a.Kind == commandspec.ArgObject {
		// Its field flags give it too: it was needed before the last
		// required one of them went.
		f.sent = strings.HasSuffix(a.Type, "!") && a.Default == nil && a.Source == nil
		f.fields = commandspec.HasFieldFlags(c, a)
	}
	if l.Inputs == nil && a.Kind == commandspec.ArgJSON && a.Items == nil {
		f.typ = "" // an older list does not say whether it is an object
	}
	if a.Items != nil {
		f.values, f.enum = a.Items.Choices, a.Items.Kind == commandspec.ArgEnum
	}
	switch {
	case a.Switch():
		f.how, f.values = "a switch", nil
		if yes, _, ok := a.Sends(); ok {
			f.sends = jsonOf(yes)
		} else {
			f.sends = "true"
		}
	case a.File:
		f.how = "a file's name"
	}
	f.def = defaultsOf(commandspec.LeftOut(l, c, a))
	// An older list does not hold what an object in the object starts with.
	f.unsaid = l.Inputs == nil && strings.Contains(a.Field, ".")
	return f
}

// defaultsOf is a flag's defaults as a change names them: `0`, "0 (30 once
// another field of opts is given)".
func defaultsOf(defaults []commandspec.Default) string {
	if len(defaults) == 0 {
		return ""
	}
	first, rest := jsonOf(defaults[0].Value), commandspec.DefaultText(defaults[1:])
	if defaults[0].None {
		first = "not sent"
	}
	if rest != "" {
		first += " (" + rest + ")"
	}
	return first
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
		switch v := l.Values[name]; {
		case v == nil:
		case commandspec.OrDefault(v.Flag, "") != "":
			flag(*v.Flag, v.Short, valueFacts(l, c, name))
		default:
			s.alone["the value "+name] = valueFacts(l, c, name)
		}
	}
	for _, a := range c.Args {
		switch {
		case a.Flag == "" && a.Positional > 0:
			s.alone[commandspec.EnvName(a.Name)] = factsOf(l, c, a)
		case a.Flag == "":
		case a.Secret:
			flag(a.Flag+"-stdin", a.Short, factsOf(l, c, a))
		default:
			flag(a.Flag, a.Short, factsOf(l, c, a))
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
	if a := c.PageSizeArg(); a != nil && s.runner[commandspec.FlagLimit] != "" {
		// The runner's --limit is this argument's flag.
		s.flags[s.runner[commandspec.FlagLimit]] = factsOf(l, c, a)
		delete(s.runner, commandspec.FlagLimit)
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
	if cu.MoreArgs {
		s.words = append(s.words, "ARGS...")
	}
	for name, f := range cu.Flags {
		if f == nil {
			f = &commandspec.CustomFlag{}
		}
		facts := flagFacts{typ: f.Type, values: f.Choices}
		if f.Required {
			facts.needed = always
		}
		flag(name, f.Short, facts)
	}
}

// surfaceChanges reports how the words and flags of one command changed.
// fields says which field of the schema an argument is (inputPlaces), told
// are the runner's flags another line tells of.
func surfaceChanges(was, now surface, fields map[string]string, told []string, set *changeSet) {
	wordChanges(was, now, set)
	at := func(name, arg string) place {
		return place{names: []spot{{name: name}}, field: fields[arg]}
	}
	for _, flag := range sortedKeys(was.flags) {
		prev := was.flags[flag]
		switch f, ok := now.flags[flag]; {
		case ok:
			for _, d := range factDiffs(prev, f) {
				set.addAt(at(flag, f.arg), d)
			}
		case now.runner[commandspec.FlagLimit] == flag: // the runner's own, on a page
		default:
			set.addAt(at(flag, prev.arg), factDiff{kind: ChangeFlagRemoved, what: "removed", text: "removed", breaks: true})
		}
	}
	for _, flag := range sortedKeys(now.flags) {
		if _, ok := was.flags[flag]; ok || was.runner[commandspec.FlagLimit] == flag {
			continue
		}
		f := now.flags[flag]
		d := factDiff{kind: ChangeFlagAdded, what: "added", text: "added"}
		if f.needed != "" {
			d.what, d.text, d.breaks = "required", "added, required"+f.needed.when(), true
		}
		set.addAt(at(flag, f.arg), d)
	}
	for _, word := range sortedKeys(now.alone) {
		if prev, ok := was.alone[word]; ok {
			for _, d := range factDiffs(prev, now.alone[word]) {
				set.addAt(at(word, now.alone[word].arg), d)
			}
		}
	}
	shortChanges(was, now, set)
	runnerChanges(was, now, told, set)
}

// wordChanges reports other positional words. More words after the ones a
// script gives leave it as it is, unless a run needs them.
func wordChanges(was, now surface, set *changeSet) {
	same := len(now.words) >= len(was.words)
	for i, w := range was.words {
		same = same && (now.words[i] == w || now.words[i] == w+"...")
	}
	if same && len(now.words) == len(was.words) {
		if wordsText(now.words) != wordsText(was.words) {
			set.keeps(ChangePositional, "takes %s by position, was %s", wordsText(now.words), wordsText(was.words))
		}
		return
	}
	if same {
		for _, w := range now.words[len(was.words):] {
			same = same && now.alone[strings.TrimSuffix(w, "...")].needed == ""
		}
		same = same && (len(was.words) == 0 || !strings.HasSuffix(was.words[len(was.words)-1], "..."))
	}
	add := set.breaks
	if same {
		add = set.keeps
	}
	add(ChangePositional, "takes %s by position, was %s", wordsText(now.words), wordsText(was.words))
}

// shortChanges reports a short form that is gone from a flag the command
// still has, or that stands for another flag now.
func shortChanges(was, now surface, set *changeSet) {
	for _, short := range sortedKeys(was.shorts) {
		flag := was.shorts[short]
		_, kept := now.flags[flag]
		here := flag // the flag's name now
		for key, f := range was.runner {
			if to := now.runner[key]; f == flag && (to != "" || !kept) {
				here, kept = to, to != ""
			}
		}
		switch to := now.shorts[short]; {
		case to == "" && kept:
			set.breaks(ChangeFlagRemoved, "%s (%s) removed", short, flag)
		case to != "" && to != here:
			set.breaks(ChangeFlagRemoved, "%s is now %s, was %s", short, to, flag)
		}
	}
}

// runnerChanges reports the runner's flags a command no longer takes, or
// takes under another name, but those another line tells of.
func runnerChanges(was, now surface, told []string, set *changeSet) {
	for _, key := range sortedKeys(was.runner) {
		flag := was.runner[key]
		_, own := now.flags[flag]
		switch to := now.runner[key]; {
		case to == flag, key == commandspec.FlagLimit && own:
		case to != "":
			set.breaks(ChangeFlagRemoved, "%s is now %s", flag, to)
		case !slices.Contains(told, key):
			set.breaks(ChangeFlagRemoved, "%s removed", flag)
		}
	}
}

// goneText names the runner's flags of keys a command has no longer, for
// the line that says why: "; --yes is gone". It is "" for none.
func goneText(was, now surface, keys ...string) string {
	var gone []string
	for _, key := range keys {
		flag := was.runner[key]
		if _, own := now.flags[flag]; flag != "" && now.runner[key] == "" && !own {
			gone = append(gone, flag)
		}
	}
	switch len(gone) {
	case 0:
		return ""
	case 1:
		return "; " + gone[0] + " is gone"
	}
	return "; " + strings.Join(gone[:len(gone)-1], ", ") + " and " + gone[len(gone)-1] + " are gone"
}

// wordsText is positional words for the summary: `A B`, or none.
func wordsText(words []string) string {
	if len(words) == 0 {
		return "none"
	}
	return "`" + strings.Join(words, " ") + "`"
}
