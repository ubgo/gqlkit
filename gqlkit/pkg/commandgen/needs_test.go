package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const needsSDL = `
input PartInput { sku: String! }
input OwnerInput { name: String! team: OwnerInput }
input NewThing { name: String! parts: [PartInput!]! owner: OwnerInput! note: String extra: OwnerInput }
input ThingPatch { name: String }
type Thing { id: ID! }
type Query { thing(id: ID!): Thing }
type Mutation { createThing(input: NewThing!): Thing! updateThing(id: ID!, input: ThingPatch!): Thing! }
`

// TestRequiredObjectFieldsNoted (G2, B4): the required input fields no flag
// of their own gives, in list items and optional objects too, are on the
// whole-object argument (Arg.Needs), a
// required input object with no required field flag is marked required,
// and the summary notes them per command, at every flatten level.
func TestRequiredObjectFieldsNoted(t *testing.T) {
	t.Parallel()
	for levels, want := range map[int]struct {
		arg   string
		needs []string
	}{
		0: {"input", []string{"extra.name", "name", "owner", "owner.name", "parts", "parts[].sku"}},
		1: {"input", []string{"extra.name", "owner", "owner.name", "parts", "parts[].sku"}},
		// owner is not a need at 2: its required --input-owner-name sends
		// it (blind test 3, D6).
		// A team is a type that holds itself: the one below the flags still
		// needs its name (blind test 8, J45).
		2: {"input", []string{"extra.name", "extra.team.name", "owner.team.name", "parts", "parts[].sku"}},
	} {
		res, err := genWith(t, needsSDL, Config{Naming: Naming{Command: GroupVerb()}, InputObjects: InputObjects{Flatten: &levels}})
		if err != nil {
			t.Fatal(err)
		}
		create := res.Model.Command("thing create")
		var whole *commandspec.Arg
		for _, a := range create.Args {
			if a.Name == want.arg && a.Field == "" {
				whole = a
			}
		}
		if whole == nil || !slices.Equal(whole.Needs, want.needs) {
			t.Errorf("flatten %d: whole input needs %v, want %v", levels, whole, want.needs)
		}
		// With no field flags (flatten 0) every field is the JSON's: no note.
		// A field with its own flag (extra.name at flatten 2) is not in the note.
		// It goes with its optional object, so it is noted apart.
		noted := slices.DeleteFunc(slices.Clone(want.needs), func(n string) bool { return n == "extra.name" || strings.Contains(n, ".team.") })
		extra := "thing create: input.extra.name is required when input.extra is given and only --" + whole.Flag + " gives it"
		if slices.Contains(res.Summary.Notes, extra) != (levels == 1) {
			t.Errorf("flatten %d: summary notes %q, want %q: %v", levels, res.Summary.Notes, extra, levels == 1)
		}
		note := "thing create: " + strings.Join(prefixed("input.", noted), ", ") + " are required and only --" + whole.Flag + " gives them"
		if slices.Contains(res.Summary.Notes, note) != (levels > 0) {
			t.Errorf("flatten %d: summary notes %q, want %q: %v", levels, res.Summary.Notes, note, levels > 0)
		}
		update := res.Model.Command("thing update")
		for _, a := range update.Args {
			if a.Name == "input" && a.Field == "" && !a.Needed() {
				t.Errorf("flatten %d: the update's required input is not marked required", levels)
			}
		}
	}
}

func prefixed(p string, s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = p + x
	}
	return out
}
