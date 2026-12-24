package commands

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestASwitchAndAValue (blind test 9, K5): an argument given by a switch
// (Bool, Invert) that a value or a lookup fills too: the kind of the switch ×
// how the hooks say both, in either order × where the value comes from × the
// switch typed or not. The switch says true or false; the value is the
// argument's own.
func TestASwitchAndAValue(t *testing.T) {
	t.Parallel()
	const sdl = `enum Mode { REPLACE MERGE }
type Query { found(v: ID): Found } type Found { mode: Mode text: String on: Boolean }
type Mutation { set(mode: Mode!): ID  text(mode: String!): ID  put(mode: Boolean!): ID }`
	for _, k := range []struct {
		field, flag, pick string
		value             string // the value's text
		sent, on, off     any    // what the value, --flag and --flag=false send
	}{
		{"set", "replace", ".found.mode", "merge", "MERGE", "REPLACE", "MERGE"},
		{"text", "replace", ".found.text", "patch", "patch", "REPLACE", "MERGE"},
		{"put", "preview", ".found.on", "true", true, false, true},
	} {
		for _, how := range []string{"switch, then Fill", "Fill, then switch", "switch, then Source", "Source, then switch", "switch with Flag, then Source"} {
			for _, from := range []string{"flag", "app", "default", "fallback", "lookup"} {
				if from == "lookup" && strings.Contains(how, "Fill") {
					continue
				}
				list := genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					v := &commandspec.Value{Flag: commandspec.Ptr("how")}
					switch from {
					case "default":
						v.Default = &k.value
					case "fallback":
						v.Fallback = &commandspec.Fallback{Query: "{ found { mode text on } }", Pick: k.pick}
					}
					m.Values = map[string]*commandspec.Value{"how": v}
					if from == "lookup" {
						m.Arguments = map[string]*commandspec.ListBinding{"how": {Resolve: &commandspec.Resolve{Query: "{ found { mode text on } }", Pick: k.pick}}}
					}
					c := m.Field(k.field)
					a := c.Arg("mode")
					first, second := func() error {
						if a.Bool = (&commandspec.BoolMap{Flag: k.flag, True: "REPLACE", False: "MERGE"}); k.field == "put" {
							a.Bool, a.Invert = nil, &commandspec.Invert{Flag: k.flag}
						}
						if strings.Contains(how, "with Flag") {
							a.Flag = k.flag
						}
						return nil
					}, func() error {
						if strings.Contains(how, "Fill") {
							return m.Fill(c, "mode", "how")
						}
						if a.Source = (&commandspec.ArgSource{Value: "how"}); from == "lookup" {
							a.Source = &commandspec.ArgSource{Resolve: "how"}
						}
						return nil
					}
					if strings.HasSuffix(how, "then switch") {
						first, second = second, first
					}
					return do(first(), second())
				}))
				for _, typed := range []string{"", "--" + k.flag, "--" + k.flag + "=false"} {
					e := newEnv(t, list)
					e.fake.on("found", `{"mode":"MERGE","text":"patch","on":true}`)
					e.fake.on(k.field, `"ok"`)
					want := map[string]any{"": k.sent, "--" + k.flag: k.on}[typed]
					if strings.HasSuffix(typed, "=false") {
						want = k.off
					}
					args := append([]string{decodeList(t, list).Commands[slices.IndexFunc(decodeList(t, list).Commands, func(c *commandspec.Command) bool { return c.Field == k.field })].Name}, strings.Fields(typed)...)
					switch {
					case from == "app":
						e.appValues["how"] = k.value
					case from == "flag" && typed == "":
						args = append(args, "--how", k.value)
					}
					at := fmt.Sprintf("%s, %s, value from %s: %v", k.field, how, from, args)
					r := e.run("", args...)
					if r.code != 0 {
						t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
						continue
					}
					if got, _ := lastSent(t, e, r, false); sentJSON(got) != sentJSON(map[string]any{"mode": want}) {
						t.Errorf("%s: sent %s, want %v", at, sentJSON(got), want)
					}
				}
			}
		}
	}
	// Two names for the switch cannot both hold, filled or not.
	_, err := buildWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		a := m.Field("set").Arg("mode")
		a.Flag, a.Bool = "swap", &commandspec.BoolMap{Flag: "replace", True: "REPLACE", False: "MERGE"}
		return m.Fill(m.Field("set"), "mode", "how")
	}))
	if err == nil || !strings.Contains(err.Error(), "Flag names its flag --swap, and Bool.Flag names it --replace") {
		t.Errorf("two names for a switch that a value fills: %v", err)
	}
}
