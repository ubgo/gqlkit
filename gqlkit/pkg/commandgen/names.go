package commandgen

import (
	"fmt"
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
	out := []string{commandspec.FlagHelp, "completion"}
	if commandspec.IsTrue(g.list.Agents.Describe) {
		out = append(out, commandspec.BuiltinDescribe)
	}
	if commandspec.IsTrue(g.list.Agents.RawAPI) {
		out = append(out, commandspec.BuiltinAPI)
	}
	return out
}

// resolveNames renames a command that still has the name Naming gave it
// when that name is taken: by a name a hook set, by an earlier generated
// one (schema order), by a built-in, or because it is a group of another
// command or the other way round. The new name is the field's name in kebab
// case at the top level (then with the kind, then a number), with a note. A
// name a hook sets is never changed: its clash fails in checkNames.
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
	auto := func(c *commandspec.Command) bool { return c.Custom == nil && g.generated[c] == c.Name }
	for _, c := range g.list.Commands {
		if !auto(c) {
			add(c.Name)
			for _, a := range c.Aliases {
				add(a)
			}
		}
	}
	for _, c := range g.list.Commands {
		if !auto(c) {
			continue
		}
		if !taken(c.Name) {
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

// checkNames fails when two commands (or aliases, or a built-in) share a
// path, naming both.
func (g *generator) checkNames() error {
	owner := map[string]string{}
	if commandspec.IsTrue(g.list.Agents.Describe) {
		owner[commandspec.BuiltinDescribe] = "built-in describe"
	}
	if commandspec.IsTrue(g.list.Agents.RawAPI) {
		owner[commandspec.BuiltinAPI] = "built-in api"
	}
	var errs []string
	for _, c := range g.list.Commands {
		paths := []string{c.Name}
		group := ""
		if i := strings.LastIndex(c.Name, " "); i >= 0 {
			group = c.Name[:i]
		}
		for _, a := range c.Aliases {
			if group != "" && !strings.Contains(a, " ") {
				a = group + " " + a
			}
			paths = append(paths, a)
		}
		for _, p := range paths {
			if prev, ok := owner[p]; ok {
				errs = append(errs, fmt.Sprintf("command %q is given by both %s and %s; rename one in a hook", p, prev, describeCmd(c)))
				continue
			}
			owner[p] = describeCmd(c)
		}
	}
	// A leaf command cannot also be a group.
	for _, c := range g.list.Commands {
		for _, d := range g.list.Commands {
			if strings.HasPrefix(d.Name, c.Name+" ") {
				errs = append(errs, fmt.Sprintf("command %q (%s) is also the group of %q (%s)", c.Name, describeCmd(c), d.Name, describeCmd(d)))
			}
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)
		return fmt.Errorf("%s", strings.Join(slices.Compact(errs), "\n"))
	}
	return nil
}
