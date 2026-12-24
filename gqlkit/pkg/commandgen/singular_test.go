package commandgen

import (
	"slices"
	"strings"
	"testing"
)

// pluralPairs are words with their plurals: each kind of ending, the
// irregular ones and the words that end in s and are no plural.
const pluralPairs = `
	todo/todos user/users entry/entries company/companies box/boxes class/classes address/addresses process/processes
	branch/branches dish/dishes buzz/buzzes status/statuses bonus/bonuses bus/buses hero/heroes video/videos photo/photos
	database/databases release/releases response/responses license/licenses house/houses warehouse/warehouses clause/clauses
	size/sizes prize/prizes course/courses archive/archives index/indexes category/categories key/keys day/days
	movie/movies cookie/cookies zombie/zombies selfie/selfies pie/pies tie/ties calorie/calories hoodie/hoodies brownie/brownies
	cache/caches niche/niches headache/headaches excuse/excuses fuse/fuses shoe/shoes toe/toes canoe/canoes
	alias/aliases canvas/canvases atlas/atlases bias/biases lens/lenses gas/gases quiz/quizzes
	index/indices vertex/vertices matrix/matrices appendix/appendices
	shelf/shelves knife/knives wife/wives life/lives leaf/leaves half/halves wolf/wolves loaf/loaves thief/thieves
	person/people child/children man/men woman/women mouse/mice foot/feet goose/geese tooth/teeth
	analysis/analyses crisis/crises diagnosis/diagnoses hypothesis/hypotheses thesis/theses synopsis/synopses
	news/news series/series species/species analytics/analytics kubernetes/kubernetes chaos/chaos`

// TestGroupVerbOneGroup: the commands of one resource are in one group,
// named by a word that is the singular, however English makes the plural:
// movies is not movy, and shelves is not shelve beside "shelf create".
func TestGroupVerbOneGroup(t *testing.T) {
	t.Parallel()
	title := func(w string) string { return strings.ToUpper(w[:1]) + w[1:] }
	for _, pair := range strings.Fields(pluralPairs) {
		one, many, _ := strings.Cut(pair, "/")
		for _, noun := range []string{one, many} {
			if got := singularWord(noun, nil); got != one {
				t.Errorf("singularWord(%q) = %q, want %q", noun, got, one)
			}
		}
		m, err := front(t, `type T { id: ID! } type Query { `+many+`: [T!]! } type Mutation { create`+title(one)+`(id: ID!): T delete`+title(many)+`(ids: [ID!]!): Int }`,
			Config{Naming: Naming{Command: GroupVerb()}}, Hook(named))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range m.Commands {
			got = append(got, c.Name)
		}
		if want := []string{one + " create", one + " delete", one + " list"}; !slices.Equal(got, want) {
			t.Errorf("%s: commands %v, want %v", pair, got, want)
		}
	}
	// Words that are no plural, and ones too short to tell, stay.
	for _, w := range []string{"ids", "dns", "aws", "basis", "access", "media", "https", "cors"} {
		if got := singularWord(w, nil); got != w {
			t.Errorf("singularWord(%q) = %q, want it kept", w, got)
		}
	}
}

// TestGroupVerbSchemaWord: a plural the rules do not know is read as the
// word the schema has: a type's name, or another field's.
func TestGroupVerbSchemaWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ sdl, want string }{
		// One object with a list and a total is no list of lists.
		{`type Line { sku: ID! } type Order { id: ID! lines: [Line!]! total: Int! } type Query { order(id: ID!): Order orders: [Order!]! }`, "order get"},
		{`type Line { sku: ID! } type Money { cents: Int! } type Cart { lines: [Line!]! total: Money! } type Query { cart: Cart }`, "cart get"},
		{`type Line { sku: ID! } type Lines { lines: [Line!]! total: Int! } type Query { cart: Lines }`, "cart list"},
		{`type Eerie { id: ID! } type Query { eeries: [Eerie!]! }`, "eerie list"},
		{`type T { id: ID! } type Query { behalves: [T!]! } type Mutation { createBehalf(id: ID!): T }`, "behalf list"},
		{`type T { id: ID! } type Query { oases: [T!]! oasis(id: ID!): T }`, "oasis list"},
		{`type T { id: ID! } type Query { axes: [T!]! axis(id: ID!): T }`, "axis list"},
		{`type T { id: ID! } type Query { mustaches: [T!]! mustache(id: ID!): T }`, "mustache list"},
	} {
		m, err := front(t, tc.sdl, Config{Naming: Naming{Command: GroupVerb()}}, Hook(named))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		var names []string
		for _, c := range m.Commands {
			names = append(names, c.Name)
			found = found || c.Name == tc.want
		}
		if !found {
			t.Errorf("%s: commands %v, want %q", tc.sdl, names, tc.want)
		}
	}
}
