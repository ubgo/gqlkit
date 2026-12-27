package cligen

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
	"github.com/vektah/gqlparser/v2/ast"
)

var (
	wordStart = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	lastUpper = regexp.MustCompile(`([A-Z])([A-Z][a-z]+)`)
)

// kebab writes a schema name in words: updateX is update-x, userIDs user-ids,
// HTTPServer http-server.
func kebab(s string) string {
	s = lastUpper.ReplaceAllStringFunc(wordStart.ReplaceAllString(s, "$1-$2"), func(m string) string {
		if len(m) == 3 && m[2] == 's' { // the plural of an acronym
			return m
		}
		return m[:1] + "-" + m[1:]
	})
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	return strings.ToLower(cmp.Or(strings.Join(words, "-"), s)) // _ has no words
}

// pascal is a schema name as a name of GraphQL and Go: _2fa is X2fa.
func pascal(s string) string {
	name := util.ToPascalCase(s)
	if s != "" && (name == "" || name[0] <= '9') {
		return "X" + name
	}
	return name
}

// verbs may end a mutation's name too: userCreate is "users create".
var verbs = []string{"add", "archive", "cancel", "create", "delete", "remove", "restore", "set", "start", "stop", "update"}

// commandName is the default command of a root field: "<things> <verb>".
// A mutation starts with its verb (deleteProject is "projects delete"); a
// query for a list is "<things> list", for one object "<things> get". A
// field of one word that answers no object is a command of that word (ping).
func commandName(kind string, f *ast.FieldDefinition) string {
	name := kebab(f.Name)
	verb, noun, two := strings.Cut(name, "-")
	if i := strings.LastIndex(name, "-"); two && slices.Contains(verbs, name[i+1:]) && !slices.Contains(verbs, verb) {
		verb, noun = name[i+1:], name[:i]
	}
	switch {
	case kind == Mutation && two:
		return plural(noun) + " " + verb
	case kind == Mutation:
		return name
	case f.Type.Elem != nil:
		return name + " list"
	case len(f.Arguments) == 0 && !two:
		return name
	}
	return plural(name) + " get"
}

// plural is the usual English plural of a word that is not one yet.
func plural(s string) string {
	switch {
	case strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		return s
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "ss"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}
