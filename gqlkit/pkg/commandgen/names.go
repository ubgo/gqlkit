package commandgen

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unsafe"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// commandName is the command name of an operation by Naming.Command, the
// field in kebab case by default.
func (g *generator) commandName(op *Operation) string {
	name := ""
	if g.cfg.Naming.Command != nil {
		name = strings.Join(strings.Fields(g.cfg.Naming.Command(op)), " ")
	}
	if name == "" {
		name = strings.Join(fieldWords(op.Name), "-")
	}
	return name
}

// GroupVerb is a Naming.Command that names commands "noun verb": a verb of
// verbs (commandspec.DefaultVerbs when none are given) at the start or end
// of the field is the verb and the rest, made singular, the group
// (createTodo is "todo create", todosConnection is "todo list"); a plural
// that can be read two ways is the one the schema has a name for (movies is
// movie beside a type Movie). A query
// with no verb is "noun list" when it reads as a list, else "noun get"; a
// mutation with no verb keeps its kebab-case name (completeAll is
// "complete-all").
func GroupVerb(verbs ...string) func(op *Operation) string {
	if len(verbs) == 0 {
		verbs = commandspec.DefaultVerbs
	}
	return func(op *Operation) string {
		words := fieldWords(op.Name)
		var verb string
		var noun []string
		switch {
		case len(words) > 1 && slices.Contains(verbs, words[0]):
			verb, noun = words[0], words[1:]
		case len(words) > 1 && slices.Contains(verbs, words[len(words)-1]):
			verb, noun = words[len(words)-1], words[:len(words)-1]
		case op.Kind == commandspec.KindQuery && op.ListLike:
			verb, noun = commandspec.DefaultQueryList, words
			if len(noun) > 1 && slices.Contains(trailingPageWords, noun[len(noun)-1]) {
				noun = noun[:len(noun)-1]
			}
		case op.Kind == commandspec.KindQuery:
			verb, noun = commandspec.DefaultQueryGet, words
		default:
			return strings.Join(words, "-")
		}
		return singular(noun, op.nouns) + " " + verb
	}
}

// resolveNames renames a command that still has the name Naming gave it
// when that name is taken: by a name a hook set, by an earlier generated
// one (schema order), by a built-in, or because it is a group of another
// command or the other way round. The new name is the field's name in kebab
// case at the top level (then with the kind, then a number), with a note. A
// name a hook sets is never changed: its clash fails in checkNames, and so
// does one that is the group of generated commands, which would otherwise
// all be renamed out of it.
func (g *generator) resolveNames() {
	names := g.namesNow()
	for _, c := range g.list.Commands {
		if n := names[c]; n != c.Name {
			g.note(c, "%s %s would be %q, which is taken; rename it in a hook to choose", c.Kind, c.Field, c.Name)
			c.Name, g.generated[c] = n, n // still no hook's
		}
	}
}

// namesNow is the name of each command if the hooks ended here: its own, or
// the one resolveNames gives it. Model.Command finds a command by it.
func (g *generator) namesNow() map[*commandspec.Command]string {
	names := make(map[*commandspec.Command]string, len(g.list.Commands))
	leaves := map[string]bool{}
	groups := map[string]bool{}
	add := func(name string) {
		leaves[name] = true
		w := strings.Fields(name)
		for i := 1; i < len(w); i++ {
			groups[strings.Join(w[:i], " ")] = true
		}
	}
	reserved := reservedWords(g.list)
	taken := func(name string) bool {
		w := strings.Fields(name)
		if len(w) == 0 || slices.Contains(reserved, w[0]) || leaves[name] || groups[name] {
			return true
		}
		for i := 1; i < len(w); i++ {
			if leaves[strings.Join(w[:i], " ")] {
				return true
			}
		}
		return false
	}
	byHooks := map[string]bool{} // the paths hooks set
	auto := func(c *commandspec.Command) bool { return !g.nameIsHooks(c) }
	for _, c := range g.list.Commands {
		names[c] = c.Name
		if !auto(c) {
			for _, p := range namePaths(c) {
				add(p)
				byHooks[p] = true
			}
		}
	}
	for _, c := range g.list.Commands {
		if !auto(c) {
			continue
		}
		if !taken(c.Name) || under(c.Name, byHooks) {
			add(c.Name)
			continue
		}
		flat := strings.Join(fieldWords(c.Field), "-")
		candidates := []string{flat, flat + "-" + c.Kind}
		for i := 2; i <= len(g.list.Commands)+2; i++ {
			candidates = append(candidates, fmt.Sprintf("%s-%s-%d", flat, c.Kind, i))
		}
		for _, n := range candidates {
			if !taken(n) {
				names[c] = n
				add(n)
				break
			}
		}
	}
	return names
}

// nameIsHooks is whether a hook gave a command its name. One that is the very
// name the field has by itself counts, since it pins it against a field the API
// adds: such a text is equal, and not the generator's own copy.
func (g *generator) nameIsHooks(c *commandspec.Command) bool {
	own := g.generated[c]
	return added(c) || c.Name != own || unsafe.StringData(c.Name) != unsafe.StringData(own)
}

// under is whether a group above the path name is in paths.
func under(name string, paths map[string]bool) bool {
	for p := commandspec.ParentPath(name); p != ""; p = commandspec.ParentPath(p) {
		if paths[p] {
			return true
		}
	}
	return false
}

// namePaths is every path a command answers to: its name and its aliases,
// each alias standing beside the name in its group ("ls" of "var list" is
// "var ls").
func namePaths(c *commandspec.Command) []string {
	paths := []string{c.Name}
	group := commandspec.ParentPath(c.Name)
	for _, a := range c.Aliases {
		paths = append(paths, strings.TrimSpace(group+" "+a))
	}
	return paths
}

// commandWord is what a word of a command's name may be.
var commandWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// checkNames fails when two commands, aliases, group aliases or built-ins
// share a path, or a command is also a group, naming both.
func (g *generator) checkNames() error {
	owner := map[string]string{}  // path -> who has it
	groups := map[string]string{} // group path -> a command in it
	var errs []string
	bad := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	take := func(c *commandspec.Command, path, who string) {
		if word := reservedWord(g.list, c, path); word != "" {
			bad("command %q (%s) takes the name of the built-in %s; rename it in a hook", path, who, word)
		} else if prev, ok := owner[path]; ok {
			bad("command %q is given by both %s and %s; rename one in a hook", path, prev, who)
		} else {
			owner[path] = who
		}
	}
	for _, c := range g.list.Commands {
		for _, w := range append(strings.Fields(c.Name), c.Aliases...) {
			if !commandWord.MatchString(w) {
				bad("command %q (%s): %q is no word to type; a name is words of letters, digits, '-', '_' and '.', and an alias one of them", c.Name, describeCmd(c), w)
			}
		}
		for _, p := range namePaths(c) {
			take(c, p, describeCmd(c))
		}
		for p := commandspec.ParentPath(c.Name); p != ""; p = commandspec.ParentPath(p) {
			if groups[p] == "" {
				groups[p] = fmt.Sprintf("%q (%s)", c.Name, describeCmd(c))
			}
		}
	}
	for _, group := range slices.Sorted(maps.Keys(g.list.Groups)) {
		if groups[group] == "" {
			bad("Groups[%q]: no command is in the group %q", group, group)
			continue
		}
		for _, a := range g.list.Groups[group] {
			take(nil, strings.TrimSpace(commandspec.ParentPath(group)+" "+a), fmt.Sprintf("Groups[%q]", group))
		}
	}
	for _, group := range slices.Sorted(maps.Keys(g.list.GroupSummaries)) {
		if groups[group] == "" {
			bad("GroupSummaries[%q]: no command is in the group %q", group, group)
		}
	}
	for path, member := range groups {
		if who, ok := owner[path]; ok {
			bad("command %q (%s) is also the group of %s", path, who, member)
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)
		return errors.New(strings.Join(slices.Compact(errs), "\n"))
	}
	return nil
}

// The top-level words cobra owns: its completion command, and the two it
// answers a shell with.
const (
	builtinCompletion = "completion"
	shellComplete     = "__complete"
	shellCompleteBare = "__completeNoDesc"
)

// reservedWords are the top-level words no command of the list may take.
func reservedWords(l *commandspec.List) []string {
	out := []string{commandspec.FlagHelp, builtinCompletion, shellComplete, shellCompleteBare}
	if commandspec.On(l.Agents.Describe) {
		out = append(out, commandspec.BuiltinDescribe)
	}
	if commandspec.On(l.Agents.RawAPI) {
		out = append(out, commandspec.BuiltinAPI)
	}
	return out
}

// reservedWord is the reserved word a path takes, or "". A command the app
// writes in Go may be its own completion: cobra then adds none.
func reservedWord(l *commandspec.List, c *commandspec.Command, path string) string {
	word, _, _ := strings.Cut(path, " ")
	if !slices.Contains(reservedWords(l), word) || word == builtinCompletion && c != nil && added(c) {
		return ""
	}
	return word
}
