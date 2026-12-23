package commandgen

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// commandName is the command name of an operation by Naming.Command (the
// field in kebab case by default), and the operation's verb (a word of
// commandspec.DefaultVerbs at either end of its name, for the hints).
func (g *generator) commandName(op *Operation) (name, verb string) {
	words := fieldWords(op.Name)
	if len(words) > 1 && slices.Contains(commandspec.DefaultVerbs, words[0]) {
		verb = words[0]
	} else if len(words) > 1 && slices.Contains(commandspec.DefaultVerbs, words[len(words)-1]) {
		verb = words[len(words)-1]
	}
	if g.cfg.Naming.Command != nil {
		name = strings.Join(strings.Fields(g.cfg.Naming.Command(op)), " ")
	}
	if name == "" {
		name = strings.Join(words, "-")
	}
	return name, verb
}

// GroupVerb is a Naming.Command that names commands "noun verb": a verb of
// verbs (commandspec.DefaultVerbs when none are given) at the start or end
// of the field is the verb and the rest, made singular, the group
// (createTodo is "todo create", todosConnection is "todo list"). A query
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
		return singular(noun) + " " + verb
	}
}

// reservedWords are top-level words a generated command may not take:
// cobra's own help and completion, and the runner's built-ins.
func (g *generator) reservedWords() []string {
	out := []string{commandspec.FlagHelp, completionWord}
	if commandspec.IsTrue(g.list.Agents.Describe) {
		out = append(out, commandspec.BuiltinDescribe)
	}
	if commandspec.IsTrue(g.list.Agents.RawAPI) {
		out = append(out, commandspec.BuiltinAPI)
	}
	return out
}

// completionWord is the command cobra adds to every root that has none.
const completionWord = "completion"

// resolveNames renames a command that still has the name Naming gave it
// when that name is taken: by a name a hook set, by an earlier generated
// one (schema order), by a built-in, or because it is a group of another
// command or the other way round. The new name is the field's name in kebab
// case at the top level (then with the kind, then a number), with a note. A
// name a hook sets is never changed: its clash fails in checkNames, and so
// does one that is the group of generated commands, which would otherwise
// all be renamed out of it.
func (g *generator) resolveNames() {
	leaves := map[string]bool{}
	groups := map[string]bool{}
	add := func(name string) {
		leaves[name] = true
		w := strings.Fields(name)
		for i := 1; i < len(w); i++ {
			groups[strings.Join(w[:i], " ")] = true
		}
	}
	reserved := g.reservedWords()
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
	auto := func(c *commandspec.Command) bool { return c.Custom == nil && g.generated[c] == c.Name }
	for _, c := range g.list.Commands {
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
				g.notes = append(g.notes, fmt.Sprintf("command %s: %s %s would be %q, which is taken; named %q (rename it in a hook to choose)", n, c.Kind, c.Field, c.Name, n))
				c.Name = n
				add(n)
				break
			}
		}
	}
}

// under is whether a group above the path name is in paths.
func under(name string, paths map[string]bool) bool {
	for p := parentPath(name); p != ""; p = parentPath(p) {
		if paths[p] {
			return true
		}
	}
	return false
}

// noteVerbless notes the name Config.Naming gave each field of two or more
// words with no verb of commandspec.DefaultVerbs (GroupVerb makes
// dailyReport "daily-report get"), as it notes clashes, so the names show
// before any hook. A one-word field (user is "user get"), a hidden
// command, a name a hook set or resolveNames changed, and the default
// Naming's (the field in kebab case) are not noted.
func (g *generator) noteVerbless() {
	if g.cfg.Naming.Command == nil {
		return
	}
	for _, c := range g.list.Commands {
		if g.verbless[c] && c.Custom == nil && !c.Hidden && g.generated[c] == c.Name {
			g.notes = append(g.notes, fmt.Sprintf("command %s: %s %s has no known verb (rename it in a hook to choose)", c.Name, c.Kind, c.Field))
		}
	}
}

// namePaths is every path a command answers to: its name and its aliases,
// a one-word alias standing beside the name in its group ("ls" of "var
// list" is "var ls").
func namePaths(c *commandspec.Command) []string {
	paths := []string{c.Name}
	group := parentPath(c.Name)
	for _, a := range c.Aliases {
		if group != "" && !strings.Contains(a, " ") {
			a = group + " " + a
		}
		paths = append(paths, a)
	}
	return paths
}

// parentPath is the group a path is in ("" at the top level).
func parentPath(p string) string {
	return p[:max(strings.LastIndex(p, " "), 0)]
}

// checkNames fails when two commands, aliases, group aliases or built-ins
// share a path, or a command is also a group, naming both.
func (g *generator) checkNames() error {
	owner := map[string]string{}  // path -> who has it
	groups := map[string]string{} // group path -> a command in it
	var errs []string
	bad := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	// An app may bring its own completion command: cobra then adds none.
	reserved := slices.DeleteFunc(g.reservedWords(), func(w string) bool { return w == completionWord })
	take := func(path, who string) {
		if word, _, _ := strings.Cut(path, " "); slices.Contains(reserved, word) {
			bad("command %q (%s) takes the name of the built-in %s; rename it in a hook", path, who, word)
		} else if prev, ok := owner[path]; ok {
			bad("command %q is given by both %s and %s; rename one in a hook", path, prev, who)
		} else {
			owner[path] = who
		}
	}
	for _, c := range g.list.Commands {
		for _, p := range namePaths(c) {
			take(p, describeCmd(c))
		}
		for p := parentPath(c.Name); p != ""; p = parentPath(p) {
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
			take(strings.TrimSpace(parentPath(group)+" "+a), fmt.Sprintf("Groups[%q]", group))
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
