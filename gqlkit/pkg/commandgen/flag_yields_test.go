package commandgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 8 (J3): the flag a positional argument keeps beside its word
// took the name of a flag the command had already (`export w1 csv --output
// yaml` meant the format, and was refused after a regeneration). It gives
// way to every other flag of the command and to every flag of the runner's
// the command takes, whichever settings name it, and nothing else is
// renamed for it. A name a hook gives still clashes.
func TestTheFlagBesideAWordGivesWay(t *testing.T) {
	t.Parallel()
	const sdl = `
type Item { id: ID! secret: String }
type Query { items(first: Int, after: String, word: ID!, more: [String!]): Conn! }
type Conn { nodes: [Item!]! pageInfo: Page! }
type Page { hasNextPage: Boolean! endCursor: String }`
	type clash struct {
		name string // the flag's name
		cfg  func(c *Config)
		hook func(m *Model, c *commandspec.Command)
	}
	cases := []clash{
		{name: "region", hook: func(m *Model, c *commandspec.Command) {
			m.Values = map[string]*commandspec.Value{"region": {Flag: commandspec.Ptr("region")}}
			c.Values, c.Custom = []string{"region"}, &commandspec.CustomSpec{Mode: commandspec.ModeWrap} // whose code reads it
		}},
		{name: "other", hook: func(_ *Model, c *commandspec.Command) {
			c.Arg("after").Flag = "other"
		}},
		{name: "as", hook: func(_ *Model, c *commandspec.Command) { c.Output = &commandspec.CommandOutput{FormatFlag: "as"} }},
		{name: "own", hook: func(_ *Model, c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Flags: map[string]*commandspec.CustomFlag{"own": {Type: commandspec.CustomFlagString}}}
		}},
		{name: "expr", cfg: func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{commandspec.FlagJQ: {Name: "expr"}} }},
	}
	for _, key := range commandspec.GlobalFlagValues {
		cases = append(cases, clash{name: key})
	}
	for _, tc := range cases {
		for _, word := range []string{"word", "more"} { // a required one, and an optional list
			schema := filepath.Join(t.TempDir(), "s.graphql")
			if err := os.WriteFile(schema, []byte(strings.ReplaceAll(sdl, word+":", strings.ReplaceAll(tc.name, "-", "_")+":")), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := Config{Schema: []string{schema}, Package: "cmdlist"}
			if tc.cfg != nil {
				tc.cfg(&cfg)
			}
			arg := strings.ReplaceAll(tc.name, "-", "_")
			build := func(more func(c *commandspec.Command)) (*Result, error) {
				return Build(cfg, Hook(func(m *Model) error {
					c := m.Field("items")
					m.App.Name = "a"
					m.Secrets.Fields = []string{"Item.secret"}
					c.Confirm = &commandspec.Confirm{Match: "after"}
					c.Arg("after").Default = "a0"
					if err := page(m, "items", commandspec.PagingSpec{Style: commandspec.PagingRelay}); err != nil {
						return err
					}
					if tc.hook != nil {
						tc.hook(m, c)
					}
					if err := m.Positional(c, arg); err != nil {
						return err
					}
					if more != nil {
						more(c)
					}
					return nil
				}))
			}
			res, err := build(nil)
			if err != nil {
				t.Errorf("--%s beside %s: %v", tc.name, word, err)
				continue
			}
			c := res.Model.Field("items")
			if a := c.Arg(arg); a.Flag != "" || a.Positional != 1 {
				t.Errorf("--%s beside %s: the word keeps --%s (position %d)", tc.name, word, a.Flag, a.Positional)
			}
			if !slices.ContainsFunc(res.Summary.Notes, func(n string) bool { return strings.Contains(n, "--"+tc.name+" is ") && strings.Contains(n, "alone") }) {
				t.Errorf("--%s beside %s: no note: %q", tc.name, word, res.Summary.Notes)
			}
			for _, f := range commandspec.MountFlags(commandspec.MountInput{List: res.Model.List, Command: c, Flags: cfg.Flags}).Mounted() {
				if f.Name != f.AppName {
					t.Errorf("--%s beside %s: the runner's --%s is --%s", tc.name, word, f.AppName, f.Name)
				}
			}
			// A name of the author's keeps the rules it had: the runner's
			// flag gets its clash prefix, another flag's fails.
			if res, err = build(func(c *commandspec.Command) { c.Arg(arg).Flag = "second" }); err != nil || res.Model.Field("items").Arg(arg).Flag != "second" {
				t.Errorf("--%s beside %s, named second: %v", tc.name, word, err)
			}
		}
	}
	// Nothing else has the name: the flag stays.
	schema := filepath.Join(t.TempDir(), "s.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Build(Config{Schema: []string{schema}, Package: "cmdlist"}, Hook(func(m *Model) error { return positional(m, "items", "word") }))
	if err != nil {
		t.Fatal(err)
	}
	if a := res.Model.Field("items").Arg("word"); a.Flag != "word" || !a.FlagYields {
		t.Errorf("without a clash: flag %q, yields %v", a.Flag, a.FlagYields)
	}
}
