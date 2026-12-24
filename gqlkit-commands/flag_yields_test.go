package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 8 (J3): the flag a positional argument keeps beside its word
// stopped an app with a flag of that name at every start (`--key clashes
// with a flag of the app`), and took a runner's flag that scripts used.
// Whatever has the name, the app's root or the runner under the app's
// settings, the word alone gives the argument, the other flag means what it
// did, and help, describe and llms.txt say so. A name of the author's
// still fails.
func TestAFlagBesideAWordNeverTakesTheAppsFlag(t *testing.T) {
	t.Parallel()
	const sdl = `type Item { id: ID! } type Query { item(id: ID!, NAME: TYPE): Item } type Mutation { deleteItem(id: ID!, NAME: TYPE): Boolean }`
	for _, name := range []string{"host", "profile", "expr", "output"} {
		for _, typ := range []string{"String!", "String", "[String!]!", "Boolean"} {
			schema := strings.ReplaceAll(strings.ReplaceAll(sdl, "NAME", name), "TYPE", typ)
			hook := func(flag string) commandgen.Option {
				return commandgen.Hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					for _, f := range []string{"item", "deleteItem"} {
						if err := m.Positional(m.Field(f), "id", name); err != nil {
							return err
						}
						if flag != "" {
							m.Field(f).Arg(name).Flag = flag
						}
					}
					return nil
				})
			}
			at := name + ": " + typ
			e := newEnv(t, genList(t, schema, hook("")))
			e.flags = map[string]FlagName{commandspec.FlagJQ: {Name: "expr"}}
			args := []string{"w1", "true", "--dry-run"}
			switch name {
			case "output":
				args = append(args, "--output", "json")
			case "expr":
				args = append(args, "--expr", ".")
			default:
				args = append(args, "--"+name, "theirs")
			}
			for _, cmd := range [][]string{{"item"}, {"item", "delete"}} {
				if cmd[0] == "item" && len(cmd) == 1 {
					cmd = []string{"item", "get"}
				}
				r := e.run("", append(cmd, args...)...)
				if got, _ := json.Marshal(dryVar(t, r, name)); r.code != 0 || !strings.Contains(string(got), "true") {
					t.Errorf("%s: %v exits %d, sent %s: %s", at, cmd, r.code, got, r.stderr)
				}
				help := e.run("", append(cmd, "--help")...).stdout
				if strings.Contains(help, "or this flag") && strings.Count(help, "or this flag") != 1 {
					t.Errorf("%s: help still gives the word a flag:\n%s", at, help)
				}
				desc := e.run("", append([]string{"describe", "--json"}, cmd...)...).stdout
				if strings.Contains(desc, `"flag":"`+name+`","arg"`) || strings.Contains(desc, "flagYields") {
					t.Errorf("%s: describe gives --%s or the setting: %s", at, name, desc)
				}
			}
			if llms := e.run("", "describe", "--llms").stdout; strings.Contains(llms, "or `--"+name+"`)") {
				t.Errorf("%s: llms.txt gives --%s:\n%s", at, name, llms)
			}
			if name == "profile" { // named --host by the author
				e = newEnv(t, genList(t, schema, hook("host")))
				if r := e.run("", "item", "get", "w1", "true"); r.code != -1 || !strings.Contains(r.stderr, "--host clashes with a flag of the app") {
					t.Errorf("%s: an author's own --host mounts: %d %s", at, r.code, r.stderr)
				}
			}
		}
	}
	// A flag that is an argument's only way in is no second way.
	e := newEnv(t, genList(t, strings.ReplaceAll(strings.ReplaceAll(sdl, "NAME", "host"), "TYPE", "String"), commandgen.Hook(func(m *commandgen.Model) error {
		return m.Positional(m.Field("item"), "id")
	})))
	if r := e.run("", "item", "get", "--id", "w1", "--dry-run"); r.code != -1 {
		t.Errorf("an argument with no word lost its --host: exit %d", r.code)
	}
}
