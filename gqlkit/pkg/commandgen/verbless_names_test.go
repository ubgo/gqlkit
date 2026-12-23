package commandgen

import (
	"slices"
	"strings"
	"testing"
)

// verblessSDL has fields with a known verb (createUser, setApiKey) and
// fields without one (dailyReport, userCount, inviteUser).
const verblessSDL = `
type User { id: ID! }
type Query { dailyReport(day: String!): String! userCount: Int! user(id: ID!): User }
type Mutation { createUser(name: String!): User! setApiKey(id: ID!, key: String!): Boolean! inviteUser(email: String!): Boolean! }
`

// TestVerblessNamesNoted (B19): the summary notes the name Naming gave
// each field of two or more words without a known verb (as it notes
// clashes), so `-bare` shows it before a hook or RequireHelp does; a
// one-word field (user is "user get") follows the noun. A newcomer learnt that dailyReport
// was "daily-report get" only from RequireHelp naming a group with no
// summary. A name a hook set, and the plain kebab names of the default
// Naming, are not noted.
func TestVerblessNamesNoted(t *testing.T) {
	t.Parallel()
	notes := func(res *Result) []string {
		var out []string
		for _, n := range res.Summary.Notes {
			if strings.Contains(n, "no known verb") {
				out = append(out, n)
			}
		}
		return out
	}
	res, err := gen(t, verblessSDL, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`command daily-report get: query dailyReport has no known verb (rename it in a hook to choose)`,
		`command invite-user: mutation inviteUser has no known verb (rename it in a hook to choose)`,
		`command user-count get: query userCount has no known verb (rename it in a hook to choose)`,
	}
	if got := notes(res); !slices.Equal(got, want) {
		t.Errorf("notes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(res.Summary.Text(), want[0]) {
		t.Errorf("Summary.Text lacks the note:\n%s", res.Summary.Text())
	}
	// A name a hook set is the hook's: no note.
	res, err = gen(t, verblessSDL, Hook(named), Hook(func(m *Model) error { return m.Rename("dailyReport", "report daily") }))
	if err != nil {
		t.Fatal(err)
	}
	if got := notes(res); len(got) != 2 || strings.Contains(strings.Join(got, "\n"), "dailyReport") {
		t.Errorf("a renamed command is still noted: %v", got)
	}
	// The default Naming names every command after its field: no note.
	res, err = genWith(t, verblessSDL, Config{}, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	if got := notes(res); len(got) != 0 {
		t.Errorf("default naming noted %v", got)
	}
}
