package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestNameClashes: a name, alias or group alias that a hook sets and that
// is taken fails generation, where Mount (or a run) failed before.
func TestNameClashes(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { thing: T things: [T!] other: T }`
	custom := func(name string) func(m *Model) error {
		return func(m *Model) error {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		}
	}
	// A generated name is changed when it is taken; one a hook set is not.
	renamed := func(field, name string, then func(m *Model) error) func(m *Model) error {
		return func(m *Model) error {
			if err := m.Rename(field, name); err != nil {
				return err
			}
			return then(m)
		}
	}
	alias := func(field string, aliases ...string) func(m *Model) error {
		return func(m *Model) error { m.Field(field).Aliases = aliases; return nil }
	}
	groups := func(g map[string][]string) func(m *Model) error {
		return func(m *Model) error { m.Groups = g; return nil }
	}
	for _, tc := range []struct {
		name string
		hook func(m *Model) error
		want string // "" generates
	}{
		{"generated name", custom("thing get"), ""},
		{"same name", renamed("thing", "thing one", custom("thing one")), `command "thing one" is given by both`},
		{"built-in", custom("describe"), "takes the name of the built-in describe"},
		{"built-in as a group", custom("api keys"), `command "api keys" (custom api keys) takes the name of the built-in api`},
		{"cobra's help", custom("help"), "takes the name of the built-in help"},
		{"built-in turned off", func(m *Model) error { m.Agents.Describe = commandspec.Ptr(false); return custom("describe")(m) }, ""},
		{"own completion", custom("completion"), ""},
		{"command and group", renamed("thing", "box one", custom("box")), `command "box" (custom box) is also the group of "box one" (query thing)`},
		{"deep group", renamed("thing", "box one", custom("box one all")), `command "box one" (query thing) is also the group of "box one all"`},
		{"alias", alias("thing", "list"), `command "thing list" is given by both`},
		{"alias of another group", alias("other", "list"), ""},
		{"group alias", groups(map[string][]string{"thing": {"items"}}), ""},
		{"group alias of no group", groups(map[string][]string{"thng": {"items"}}), `Groups["thng"]: no command is in the group "thng"`},
		{"group alias taken", func(m *Model) error { m.Groups = map[string][]string{"thing": {"items"}}; return custom("items")(m) }, `command "items" is given by both custom items and Groups["thing"]`},
		{"group summary", func(m *Model) error { m.GroupSummaries = map[string]string{"thing": "Things"}; return nil }, ""},
		{"group summary of no group", func(m *Model) error { m.GroupSummaries = map[string]string{"thng": "Things"}; return nil }, `GroupSummaries["thng"]: no command is in the group "thng"`},
		{"group alias is a group", groups(map[string][]string{"thing": {"other"}}), `command "other" (Groups["thing"]) is also the group of "other get"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := gen(t, sdl, Hook(named), Hook(tc.hook))
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("err = %v, want none", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestAliasKeepsItsGroup: an alias stands beside its command ("var ls"),
// so a generated top-level command of that word keeps its name.
func TestAliasKeepsItsGroup(t *testing.T) {
	t.Parallel()
	out, err := genWith(t, `type T { id: ID! } type Query { things: [T!] ls: T }`, Config{}, Hook(func(m *Model) error {
		c := m.Field("things")
		c.Name, c.Aliases = "thing list", []string{"ls"}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Model.Field("ls").Name; got != "ls" {
		t.Errorf("the ls query is named %q, want ls", got)
	}
}
