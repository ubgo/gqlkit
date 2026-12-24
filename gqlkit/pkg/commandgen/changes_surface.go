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
	// given are the positional words and the values by name ("ID", "the
	// value region"), and alone those with no flag beside them.
	given  map[string]flagFacts
	alone  map[string]bool
	wholes map[string]wholeWay // the input object arguments, by name
	shown  map[string]bool     // the objects some field of which has a flag
	list   *commandspec.List
	paging string
}

// wholeWay is how an input object is given: whole, as JSON, by a flag or a
// word of its own, and by flags of its fields.
type wholeWay struct {
	flagFacts
	whole bool
}

// factsOf reads an argument's flagFacts.
func factsOf(l *commandspec.List, c *commandspec.CommandFacts, a *commandspec.Arg) flagFacts {
	f := flagFacts{
		arg: a.Name, of: a.Var, field: a.Field, typ: a.Type, reads: readKind(a.Kind, a.Type), enum: a.Kind == commandspec.ArgEnum, values: a.Choices,
		object: a.Kind == commandspec.ArgObject || l.Inputs[commandspec.NamedType(a.Type)] != nil,
		splits: a.PlainList() && l.Flags.Lists.Comma == commandspec.CommaAll,
		json:   a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject, noEmpty: needsID(a.Type) && (a.Required || a.List || a.Field != ""),
	}
	switch when := commandspec.RequiredWhen(c, a); {
	case commandspec.AlwaysNeeded(c, a):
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
	if a.Kind == commandspec.ArgJSON && a.Items == nil && (l.Inputs == nil || strings.HasPrefix(a.Type, "[[") && l.Inputs[commandspec.NamedType(a.Type)] == nil) {
		f.typ = "" // an older list does not say what it holds: objects, an enum's values
	}
	if a.Items != nil {
		f.values, f.enum = a.Items.Choices, a.Items.Kind == commandspec.ArgEnum
	}
	switch {
	case a.Switch():
		f.how, f.values = "a switch", nil
		if yes, no, ok := a.Sends(); ok {
			f.sends = jsonOf(yes)
			if a.Bool != nil {
				f.off = jsonOf(no)
			}
		} else {
			f.sends = "true"
		}
	case a.File:
		f.how = "a file's name"
	}
	f.def = defaultsOf(commandspec.LeftOut(c, a))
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
	s := surface{flags: map[string]flagFacts{}, shorts: map[string]string{}, runner: map[string]string{}, given: map[string]flagFacts{}, alone: map[string]bool{}, wholes: map[string]wholeWay{}, shown: map[string]bool{}, list: l}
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
	s.values(c, flag)
	facts := commandspec.FactsOf(l, c)
	for _, a := range c.Args {
		f := factsOf(l, facts, a)
		if a.Positional > 0 {
			f.word = commandspec.EnvName(a.Name)
			s.given[f.word] = f
			s.alone[f.word] = a.Flag == ""
		}
		if a.Field != "" && a.Flag != "" {
			s.shown[objectOf(a.Var, a.Field)] = true
		}
		if a.Kind == commandspec.ArgObject && a.Field == "" {
			s.wholes[a.Name] = wholeWay{flagFacts: f, whole: a.Flag != "" || a.Positional > 0}
		}
		switch {
		case a.Flag == "":
		case a.Secret:
			flag(a.Flag+"-stdin", a.Short, f)
		default:
			flag(a.Flag, a.Short, f)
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
		s.flags[s.runner[commandspec.FlagLimit]] = factsOf(l, facts, a)
		delete(s.runner, commandspec.FlagLimit)
	}
	if c.Paging != nil {
		s.paging = cmp.Or(c.Paging.Style, "paged")
	}
	return s
}

// values adds the command's named values.
func (s *surface) values(c *commandspec.Command, flag func(name, short string, f flagFacts)) {
	for _, name := range c.Values {
		v := s.list.Values[name]
		if v == nil {
			continue
		}
		f := valueFacts(s.list, c, name)
		f.word = "the value " + name
		s.given[f.word] = f
		if commandspec.OrDefault(v.Flag, "") != "" {
			flag(*v.Flag, v.Short, f)
		} else {
			s.alone[f.word] = true
		}
	}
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
		if f.needed != "" && !secondWay(was, now, f) {
			d.what, d.text, d.breaks = "required", "added, required"+f.needed.when(), true
		}
		set.addAt(at(flag, f.arg), d)
	}
	for _, word := range sortedKeys(now.given) {
		prev, ok := was.given[word]
		if !ok || !was.alone[word] && !now.alone[word] {
			continue // new, or its flag's line tells
		}
		for _, d := range factDiffs(prev, now.given[word]) {
			set.addAt(at(word, now.given[word].arg), d)
		}
	}
	shortChanges(was, now, set)
	runnerChanges(was, now, told, set)
}

// secondWay reports whether a new flag a run needs gives only what a
// script gave another way that is still there: the word or the value it
// stands beside, an object's JSON that had to hold the field, or the field
// flags of an object. Such a script runs as it did; what changed of that
// other way is told where it is.
func secondWay(was, now surface, f flagFacts) bool {
	if was.alone[f.word] {
		_, still := now.given[f.word]
		return still
	}
	before, after := was.wholes[f.of], now.wholes[f.of]
	switch {
	case f.of == "":
		return false
	case f.field == "": // the object itself, or no object
		return before.fields && after.fields && (before.sent || before.needed != "")
	case !before.whole || !after.whole:
		return false
	case was.list.Inputs == nil:
		// An older list names an object's fields by their flags alone. With
		// none it does not say which of them the JSON had to hold.
		return !was.shown[objectOf(f.of, f.field)]
	}
	field := inputFieldAt(was.list, before.typ, f.field)
	return field != nil && field.Needed()
}

// objectOf is the object that holds a field of an argument of the API:
// "boat.crew" of boat and "crew.chief".
func objectOf(of, field string) string {
	path := of + "." + field
	return path[:strings.LastIndex(path, ".")]
}

// inputFieldAt is the field at a dotted path of an input object type, nil
// where the list does not have it.
func inputFieldAt(l *commandspec.List, typ, path string) *commandspec.InputField {
	name, rest, deeper := strings.Cut(path, ".")
	t := l.Inputs[commandspec.NamedType(typ)]
	if t == nil {
		return nil
	}
	f := t.Field(name)
	if f == nil || !deeper {
		return f
	}
	return inputFieldAt(l, f.Type, rest)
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
			same = same && (!now.alone[strings.TrimSuffix(w, "...")] || now.given[strings.TrimSuffix(w, "...")].needed == "")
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
