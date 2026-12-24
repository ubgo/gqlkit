package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// trailingPageWords are dropped from a paged query's noun: "todosConnection"
// names the same things as "todos".
var trailingPageWords = []string{"connection", "page"}

// fallbackSummary is a command's summary when the schema gives none: a
// sentence built from the operation's name and kind ("Create a todo", "List
// todos", "Get a user", "Run the ping query"), so no command is ever listed
// without one. A name it cannot read is quoted by the last form: an odd sentence
// is worse than a plain one.
func (g *generator) fallbackSummary(op *Operation) string {
	f, words := op.Field, fieldWords(op.Field.Name)
	neutral := sentence(append(append([]string{"run", "the"}, words...), op.Kind))
	if op.Kind == commandspec.KindMutation {
		if verb, noun := verbOf(words); verb != "" && readable(noun) {
			return sentence(append([]string{verb}, withArticle(noun)...))
		}
		if len(words) == 2 && slices.Contains(phrasalVerbs, words[0]) && slices.Contains([]string{"in", "out", "up", "off"}, words[1]) {
			return sentence(words) // signIn, logOut
		}
		return neutral
	}
	object, last := g.isObject(f.Type), words[len(words)-1]
	switch {
	case slices.Contains(prepositions, last), len(words) > 1 && (last == "list" || last == "get"):
		return neutral
	case len(words) > 1 && slices.Contains(queryVerbs, words[0]):
		if words[0] == commandspec.DefaultQueryList || !readable(words[1:]) {
			return sentence(words)
		}
		return sentence(append([]string{words[0]}, withArticle(words[1:])...))
	case op.ListLike:
		noun := words
		if len(noun) > 1 && slices.Contains(trailingPageWords, last) {
			noun = noun[:len(noun)-1]
		}
		if !anyPlural(noun) {
			return sentence(append(append([]string{"list"}, noun...), "results"))
		}
		return sentence(append([]string{"list"}, noun...))
	case object && len(f.Arguments) == 0:
		// A query with no arguments reads one thing (me, viewer, settings).
		if len(words) == 1 && words[0] == "me" {
			return "Show me"
		}
		return sentence(append([]string{"show", "the"}, words...))
	case object:
		return sentence(append([]string{"get"}, withArticle(words)...))
	}
	return neutral
}

// strongVerbs end a name that starts with its noun, whatever that noun may mean
// as a verb: placeCreate creates a place.
var strongVerbs = []string{"create", "delete", "update", "add", "remove", "upsert"}

// mutationVerbs are the other words a mutation's name is read by. A word that is
// more often a noun (order, plan, report, issue) is not one of them.
var mutationVerbs = append(strings.Fields(`accept activate apply approve archive assign attach block buy change clear clone close
	complete confirm connect deactivate deploy destroy detach disconnect drop duplicate edit enroll extend finish flush generate
	grant hide insert install invite join leave link load lock make mark merge modify mute notify open pause pay pick place plant
	preview prune publish purge put rebuild recover refresh refund register reindex reject release rename renew reopen reorder replace
	request resend reset resolve resume retrain retry revert rotate run save schedule scrap share skip submit subscribe suspend
	sync tag train transfer trigger unarchive unassign unblock undo uninstall unlink unlock unmute unpublish unset unsubscribe
	upgrade upload use validate verify wipe withdraw write`), commandspec.DefaultVerbs...)

// firstVerbs are verbs at the start of a mutation's name and things at its end:
// testStorage tests a storage, createTest creates a test.
var firstVerbs = []string{"test", "check"}

// queryVerbs are the first words of a query's name that say what it does.
var queryVerbs = []string{"get", "list", "find", "search", "fetch", "show", "read", "check", "count", "export", "preview", "validate", "verify"}

// phrasalVerbs take a small word behind them, and no object: signIn.
var phrasalVerbs = []string{"sign", "log", "check", "opt"}

var prepositions = []string{"by", "for", "to", "of", "in", "from", "with", "on", "at"}

// verbOf is the verb of a mutation's name and what it does it to: the first word
// (createTodo) or the last (todoCreate). "" is a name with none, or with one at
// each end, where either may be meant (requestPasswordReset).
func verbOf(words []string) (verb string, noun []string) {
	last := len(words) - 1
	if last < 1 {
		return "", nil
	}
	is := func(w string) bool { return slices.Contains(strongVerbs, w) || slices.Contains(mutationVerbs, w) }
	first, final := words[0], words[last]
	switch {
	case is(first) && is(final) && last > 1:
		return "", nil
	case is(final) && (!is(first) || slices.Contains(strongVerbs, final) && !slices.Contains(strongVerbs, first)):
		return final, words[:last]
	case is(first), slices.Contains(firstVerbs, first):
		return first, words[1:]
	}
	return "", nil
}

// readable is whether words are the name of a thing: none ends in "by", joins two
// with "or", or is a word that only says which.
func readable(noun []string) bool {
	if slices.Contains(prepositions, noun[len(noun)-1]) || slices.Contains(prepositions, noun[0]) {
		return false
	}
	return !slices.ContainsFunc(noun, func(w string) bool {
		return slices.Contains([]string{"or", "and", "bulk", "batch"}, w)
	}) && (len(noun) > 1 || noun[0] != "legacy")
}

// withArticle puts "a", "an" or "the" before a singular noun phrase. A plural one
// ("users by role"), one that says how many ("all todos") and what is not counted
// ("access") stand as they are; "users one" is a user.
func withArticle(noun []string) []string {
	if n := len(noun); n > 1 && noun[n-1] == "one" && singularWord(noun[n-2], nil) != noun[n-2] {
		noun = append(slices.Clone(noun[:n-2]), singularWord(noun[n-2], nil))
	}
	head := noun
	if at := slices.IndexFunc(noun, func(w string) bool { return slices.Contains(prepositions, w) }); at > 0 {
		head = noun[:at]
	}
	last := head[len(head)-1]
	switch {
	case singularWord(last, nil) != last, slices.Contains([]string{"access", "content", "data", "feedback", "html", "info", "information", "json", "media", "meta", "metadata"}, last),
		slices.Contains([]string{"all", "any", "both", "each", "every", "many", "me", "my", "one", "some"}, noun[0]):
		return noun
	case slices.Contains([]string{"current", "default", "first", "last", "latest", "next", "previous"}, noun[0]):
		return append([]string{"the"}, noun...)
	}
	return append([]string{article(noun[0])}, noun...)
}

// spelled are words said letter by letter, or with a silent h, that take "an".
var spelled = []string{
	"faq", "heir", "honest", "honor", "hour", "html", "http", "https", "llm", "mcp", "mfa", "nft", "npm", "rsa", "rss", "sdk", "sla", "sms", "smtp", "ssh", "ssl", "sso", "svg", "xml",
	"f", "h", "l", "m", "n", "r", "s", "x",
}

// article is "an" before a word that starts with a vowel sound, else "a":
// "an item", "an update", "an SSH key", "a user", "a URL", "a one-time code".
func article(w string) string {
	starts := func(with ...string) bool {
		return slices.ContainsFunc(with, func(p string) bool { return strings.HasPrefix(w, p) })
	}
	switch {
	case slices.Contains(spelled, w):
		return "an"
	case w == "u", w == "one", w == "once", starts("eu", "us", "uri", "url", "uu", "uti"), starts("uni") && !starts("unid", "unim", "unin"):
		return "a"
	case strings.ContainsRune("aeiou", rune(w[0])):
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
		if singularWord(w, nil) != w {
			return true
		}
	}
	return false
}

// fieldWords splits a field name into lower-case words; a name with no
// letters or digits of its own ("_", a federation placeholder) is one word.
func fieldWords(name string) []string {
	if w := commandspec.CamelWords(name); len(w) > 0 {
		return w
	}
	return []string{strings.ToLower(name)}
}
