package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// trailingPageWords are dropped from a paged query's noun: "todosConnection"
// names the same things as "todos".
var trailingPageWords = []string{"connection", "page"}

// fallbackSummary is a command's summary when the schema gives none: a
// sentence built from the operation's name and kind ("Create a todo", "List
// todos", "Get a user", "Run the ping query"), so no command is ever listed
// without one.
func (g *generator) fallbackSummary(f *ast.FieldDefinition, kind string, sh shape, listLike bool) string {
	words := fieldWords(f.Name)
	verbFirst := len(words) > 1 && (kind == commandspec.KindMutation || slices.Contains(commandspec.DefaultVerbs, words[0]))
	switch {
	case verbFirst:
		return sentence(append([]string{words[0]}, withArticle(words[1:])...))
	case kind == commandspec.KindQuery && listLike:
		noun := words
		if len(noun) > 1 && slices.Contains(trailingPageWords, noun[len(noun)-1]) {
			noun = noun[:len(noun)-1]
		}
		if !anyPlural(noun) {
			return sentence(append(append([]string{"list"}, noun...), "results"))
		}
		return sentence(append([]string{"list"}, noun...))
	case kind == commandspec.KindQuery && sh.itemType != nil && len(f.Arguments) == 0:
		// A query with no arguments reads one thing (me, viewer, settings).
		if len(words) == 1 && words[0] == "me" {
			return "Show me"
		}
		return sentence(append([]string{"show", "the"}, words...))
	case kind == commandspec.KindQuery && sh.itemType != nil:
		return sentence(append([]string{"get"}, withArticle(words)...))
	}
	return sentence(append(append([]string{"run", "the"}, words...), kind))
}

// withArticle puts "a" or "an" before a singular noun phrase; a plural one
// ("all todos", "users") is returned as it is.
func withArticle(noun []string) []string {
	last := noun[len(noun)-1]
	if depluralise(last) != last || slices.Contains([]string{"all", "every", "each", "many"}, noun[0]) {
		return noun
	}
	return append([]string{article(noun[0])}, noun...)
}

// article is "an" before a word that starts with a vowel sound, else "a":
// "an item", "an update", "a user", "a URL".
func article(w string) string {
	switch {
	case strings.ContainsRune("aeio", rune(w[0])):
		return "an"
	case w[0] == 'u':
		for _, p := range []string{"us", "uni", "uri", "url", "uu", "uti"} {
			if strings.HasPrefix(w, p) {
				return "a"
			}
		}
		return "an"
	}
	return "a"
}

// sentence joins words into a sentence with a capital first letter.
func sentence(words []string) string {
	s := strings.Join(words, " ")
	return strings.ToUpper(s[:1]) + s[1:]
}

// anyPlural reports whether a word of a noun phrase is plural ("widgets by
// offset" is; "search" is not).
func anyPlural(words []string) bool {
	for _, w := range words {
		if depluralise(w) != w {
			return true
		}
	}
	return false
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
