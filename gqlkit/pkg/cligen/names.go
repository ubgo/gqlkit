package cligen

import (
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
	"github.com/vektah/gqlparser/v2/ast"
)

func kebab(s string) string {
	return strings.Trim(strings.ReplaceAll(util.ToSnakeCase(s), "_", "-"), "-")
}

// commandName is the default command of a root field: "<things> <verb>".
// A mutation starts with its verb (deleteProject is "projects delete"); a
// query for a list is "<things> list", for one object "<things> get". A
// field of one word that answers no object is a command of that word (ping).
func commandName(kind string, f *ast.FieldDefinition) string {
	name := kebab(f.Name)
	verb, noun, two := strings.Cut(name, "-")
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
