package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// trailingPageWords are dropped from a paged query's noun: "todosConnection"
// names the same things as "todos".
var trailingPageWords = []string{"connection", "page"}

// commandName derives the command path of a root field from the naming
// rules, unless the config names it. It also returns the verb.
func (g *generator) commandName(f *ast.FieldDefinition, kind string, listLike bool) (name, verb string, err error) {
	if cc := g.cfg.Commands.Fields[f.Name]; cc != nil && cc.Name != "" {
		words := strings.Fields(cc.Name)
		return strings.Join(words, " "), words[len(words)-1], nil
	}
	n := g.cfg.Naming
	words := commandspec.CamelWords(f.Name)
	var noun []string
	switch {
	case len(words) > 1 && slices.Contains(n.Verbs, words[0]):
		verb, noun = words[0], words[1:]
	case len(words) > 1 && slices.Contains(n.Verbs, words[len(words)-1]):
		verb, noun = words[len(words)-1], words[:len(words)-1]
	case kind == commandspec.KindQuery && listLike:
		verb, noun = n.QueryList, words
		if len(noun) > 1 && slices.Contains(trailingPageWords, noun[len(noun)-1]) {
			noun = noun[:len(noun)-1]
		}
	case kind == commandspec.KindQuery:
		verb, noun = n.QueryGet, words
	default:
		return "", "", fmt.Errorf("%s: cannot split %q into a noun and a verb (no word of naming.verbs at its start or end); set commands.%s.name", kind, f.Name, f.Name)
	}
	group := g.singular(noun)
	if n.Style == commandspec.StyleFlat {
		return verb + "-" + group, verb, nil
	}
	return group + " " + verb, verb, nil
}

// singular de-pluralises the last word of a noun and kebab-joins it,
// applying naming.singular first.
func (g *generator) singular(noun []string) string {
	whole := strings.Join(noun, "-")
	if s, ok := g.cfg.Naming.Singular[whole]; ok {
		return s
	}
	last := noun[len(noun)-1]
	if s, ok := g.cfg.Naming.Singular[last]; ok {
		last = s
	} else {
		last = depluralise(last)
	}
	out := append(slices.Clone(noun[:len(noun)-1]), last)
	return strings.Join(out, "-")
}

// depluralise turns a plural English word into its singular, for the common
// regular cases. Irregular ones go in naming.singular.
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
