package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// trailingPageWords are dropped from a paged query's noun: "todosConnection"
// names the same things as "todos".
var trailingPageWords = []string{"connection", "page"}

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

// singular de-pluralises the last word of a noun and kebab-joins it.
func singular(noun []string) string {
	out := append(slices.Clone(noun[:len(noun)-1]), depluralise(noun[len(noun)-1]))
	return strings.Join(out, "-")
}

// depluralise turns a plural English word into its singular, for the common
// regular cases. Irregular ones are renamed in a hook.
func depluralise(w string) string {
	switch {
	case len(w) <= 3:
		return w
	case strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "sses"), strings.HasSuffix(w, "xes"), strings.HasSuffix(w, "ches"), strings.HasSuffix(w, "shes"), strings.HasSuffix(w, "zes"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "ss"), strings.HasSuffix(w, "us"), strings.HasSuffix(w, "is"):
		return w
	case strings.HasSuffix(w, "s"):
		return w[:len(w)-1]
	}
	return w
}

// firstSentence is the first paragraph up to its first ". ".
func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	// The first paragraph, with its wrapped lines joined: a description
	// wrapped mid-sentence keeps the whole sentence.
	if i := strings.Index(s, "\n\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	return s
}

// fieldWords splits a field name into lower-case words; a name with no
// letters or digits of its own ("_", a federation placeholder) is one word.
func fieldWords(name string) []string {
	if w := commandspec.CamelWords(name); len(w) > 0 {
		return w
	}
	return []string{strings.ToLower(name)}
}
