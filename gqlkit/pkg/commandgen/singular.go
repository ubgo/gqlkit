package commandgen

import (
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// singular makes the last word of a noun singular and kebab-joins it; known
// are the last words of the schema's names (schemaNouns).
func singular(noun []string, known map[string]bool) string {
	out := append(slices.Clone(noun[:len(noun)-1]), singularWord(noun[len(noun)-1], known))
	return strings.Join(out, "-")
}

// schemaNouns are the last words of a schema's type and root field names:
// a plural whose singular is one of them is the plural of that.
func schemaNouns(schema *ast.Schema) map[string]bool {
	known := map[string]bool{}
	add := func(name string) {
		w := fieldWords(name)
		known[w[len(w)-1]] = true
	}
	for name, def := range schema.Types {
		if !def.BuiltIn && def != schema.Query && def != schema.Mutation && def != schema.Subscription {
			add(name)
		}
	}
	for _, root := range []*ast.Definition{schema.Query, schema.Mutation} {
		if root == nil {
			continue
		}
		for _, f := range root.Fields {
			add(f.Name)
		}
	}
	return known
}

// singularWord is the singular of a plural English word, and any other word
// as it is. Where the ending has two readings (movies: movie, movy), the
// one that is a word of the schema (known) wins, else the usual one.
func singularWord(w string, known map[string]bool) string {
	usual := singularRule(w)
	if usual == w || known[usual] {
		return usual
	}
	stems := []string{strings.TrimSuffix(w, "s")}
	if s, ok := strings.CutSuffix(w, "ies"); ok {
		stems = append(stems, s+"y")
	}
	if s, ok := strings.CutSuffix(w, "ves"); ok {
		stems = append(stems, s+"f", s+"fe")
	}
	if s, ok := strings.CutSuffix(w, "es"); ok {
		stems = append(stems, s, s+"is")
	}
	for _, s := range stems {
		if s != w && known[s] {
			return s
		}
	}
	return usual
}

// singularRule is the singular of a word by its spelling alone.
func singularRule(w string) string {
	if s, ok := irregular[w]; ok {
		return s
	}
	if len(w) <= 3 || slices.Contains(sameInPlural, w) {
		return w
	}
	cut := func(n int) string { return w[:len(w)-n] }
	ends := func(endings ...string) bool {
		return slices.ContainsFunc(endings, func(e string) bool { return strings.HasSuffix(w, e) })
	}
	switch {
	case !ends("s"), ends("ss", "us", "is"):
		return w
	case ends("ies"):
		return cut(3) + "y"
	case ends("ouses", "auses"): // warehouse, clause
		return cut(1)
	case ends("sses", "xes", "ches", "shes", "zzes", "tzes", "oes", "uses"): // address, box, branch, dish, buzz, hero, status
		return cut(2)
	}
	return cut(1)
}

// sameInPlural are words that end in s and are no plural, or have none.
var sameInPlural = strings.Fields("alias analytics atlas bias canvas chaos cors devops https kubernetes kudos lens news pancreas postgres series species")

// irregular are the plurals whose singular the rules of singularRule miss.
var irregular = plurals(`
	ache avalanche cache cliche headache niche
	birdie bookie brownie calorie collie cookie cutie die foodie freebie genie goalie groupie hippie hoodie indie junkie lie magpie movie necktie newbie pie prairie rookie selfie smoothie tie veggie zombie
	abuse excuse fuse muse reuse ruse use
	canoe foe hoe oboe shoe toe
	aliases/alias atlases/atlas biases/bias canvases/canvas gases/gas irises/iris lenses/lens quizzes/quiz
	appendices/appendix indices/index matrices/matrix vertices/vertex
	analyses/analysis crises/crisis diagnoses/diagnosis hypotheses/hypothesis parentheses/parenthesis synopses/synopsis theses/thesis
	calves/calf elves/elf halves/half knives/knife leaves/leaf lives/life loaves/loaf scarves/scarf selves/self shelves/shelf thieves/thief wives/wife wolves/wolf
	children/child feet/foot geese/goose men/man mice/mouse people/person teeth/tooth women/woman
`)

// plurals reads a table of plural/singular pairs; a word alone is a
// singular whose plural only adds an s.
func plurals(table string) map[string]string {
	out := map[string]string{}
	for _, entry := range strings.Fields(table) {
		plural, one, pair := strings.Cut(entry, "/")
		if !pair {
			plural, one = entry+"s", entry
		}
		out[plural] = one
	}
	return out
}
