package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const inputSchema = `
	input Address { city: String! zip: String }
	input NewUser { name: String! address: Address }
	type User { id: ID! name: String a: String b: String c: String }
	type Query { users: [User!]! }
	type Mutation { addUser(input: NewUser!): User }`

// TestInputObjectSettings: every Config.InputObjects setting changes the
// flags (they were list settings that a hook could change with no effect).
func TestInputObjectSettings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   InputObjects
		want string
	}{
		{"default", InputObjects{}, "name input-json"},
		{"two levels", InputObjects{Flatten: commandspec.Ptr(2)}, "name city zip input-json"},
		{"whole only", InputObjects{Flatten: commandspec.Ptr(0)}, "input-json"},
		{"prefix", InputObjects{Flatten: commandspec.Ptr(2), Prefix: true}, "input-name input-address-city input-address-zip input-json"},
		{"whole flag", InputObjects{WholeFlag: "json-<arg>"}, "name json-input"},
		{"fixed whole flag", InputObjects{WholeFlag: "body"}, "name body"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := genWith(t, inputSchema, Config{InputObjects: tc.in})
			if err != nil {
				t.Fatal(err)
			}
			var flags []string
			for _, a := range out.Model.Field("addUser").Args {
				flags = append(flags, a.Flag)
			}
			if got := strings.Join(flags, " "); got != tc.want {
				t.Errorf("flags = %s, want %s", got, tc.want)
			}
		})
	}
	for want, in := range map[string]InputObjects{
		"Flatten is -1":            {Flatten: commandspec.Ptr(-1)},
		`WholeFlag "--<arg> json"`: {WholeFlag: "--<arg> json"},
	} {
		if _, err := genWith(t, inputSchema, Config{InputObjects: in}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

// TestMaxColumnsInAHook: the default columns are picked before the hooks
// run, so a hook's Output.Table.MaxColumns changed nothing.
func TestMaxColumnsInAHook(t *testing.T) {
	t.Parallel()
	limit := Hook(func(m *Model) error { m.Output.Table.MaxColumns = 2; return nil })
	titles := func(out *Result) string {
		var ts []string
		for _, c := range out.Model.Field("users").Output.Columns {
			ts = append(ts, c.Title)
		}
		return strings.Join(ts, " ")
	}
	out, err := gen(t, inputSchema, limit)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(out); got != "ID NAME" {
		t.Errorf("columns = %s, want the first two", got)
	}
	// Columns a hook chose are not cut, whether replaced or edited in place.
	for want, edit := range map[string]func(c *commandspec.Command){
		"A B C":          func(c *commandspec.Command) { c.Output.Columns = commandspec.Columns("a", "b", "c") },
		"KEY NAME A B C": func(c *commandspec.Command) { c.Output.Columns[0].Title = "KEY" },
	} {
		out, err := gen(t, inputSchema, limit, Hook(func(m *Model) error { edit(m.Field("users")); return nil }))
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(out); got != want {
			t.Errorf("columns = %s, want %s", got, want)
		}
	}
}

// TestClashNoteFollowsFlagSettings: the summary note on an API argument
// named like a runner flag uses the app's names and clash prefix
// (Config.Flags, ClashPrefix). v0.14.4 named the defaults: an argument
// named force beside --yes renamed to --force got no note, one named yes
// got a note about a clash that no longer happens, and the clash name was
// always --cli-<name>.
func TestClashNoteFollowsFlagSettings(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! }
	type Query { t(id: ID!): T }
	type Mutation { approve(id: ID!, yes: Boolean, force: Boolean): T! }`
	out, err := genWith(t, sdl, Config{Flags: map[string]commandspec.FlagSetting{commandspec.FlagYes: {Name: "force"}}, ClashPrefix: "x-"})
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(out.Summary.Notes, "\n")
	if !strings.Contains(notes, "--force is the API's argument force") || !strings.Contains(notes, "--x-force") {
		t.Errorf("no note on --force with the app's clash prefix:\n%s", notes)
	}
	if strings.Contains(notes, "--yes is the API's argument") {
		t.Errorf("a note on --yes, which the app renamed:\n%s", notes)
	}
}
