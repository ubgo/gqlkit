package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAFlagOrWordBeatsWhatFillsIt keeps what a hook asks beside a filled
// argument: a flag it chose, before m.Fill or after, gives the value for one
// run, and so does the word of an argument a lookup fills.
func TestAFlagOrWordBeatsWhatFillsIt(t *testing.T) {
	t.Parallel()
	flag := func(_ *commandgen.Model, c *commandspec.Command) error { c.Arg("id").Flag = "bolt"; return nil }
	fill := func(m *commandgen.Model, c *commandspec.Command) error { return m.Fill(c, "id", "v") }
	word := func(m *commandgen.Model, c *commandspec.Command) error { return m.Positional(c, "id") }
	lookup := func(m *commandgen.Model, c *commandspec.Command) error {
		m.Arguments = map[string]*commandspec.ListBinding{"boltId": {Resolve: &commandspec.Resolve{Query: "query { first }", Pick: ".first"}}}
		c.Arg("id").Source = &commandspec.ArgSource{Resolve: "boltId"}
		return nil
	}
	type step = func(*commandgen.Model, *commandspec.Command) error
	for name, tc := range map[string]struct {
		steps []step
		give  []string
	}{
		"Flag, Fill":         {[]step{flag, fill}, []string{"--bolt", "mine"}},
		"Fill, Flag":         {[]step{fill, flag}, []string{"--bolt", "mine"}},
		"Positional, lookup": {[]step{word, lookup}, []string{"mine"}},
		"lookup, Positional": {[]step{lookup, word}, []string{"mine"}},
	} {
		list := genList(t, `type Query { bolt(id: ID!): String first: ID }`, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr(""), Default: commandspec.Ptr("filled")}}
			for _, s := range tc.steps {
				if err := s(m, m.Field("bolt")); err != nil {
					return err
				}
			}
			return m.Rename("bolt", "bolt")
		}))
		for want, args := range map[string][]string{"filled": {"bolt"}, "mine": append([]string{"bolt"}, tc.give...)} {
			e := newEnv(t, list)
			e.fake.on("bolt", `"ok"`)
			e.fake.on("first", `"filled"`)
			r := e.run("", args...)
			reqs := e.fake.requests()
			if r.code != 0 || len(reqs) == 0 || !strings.Contains(sentJSON(reqs[len(reqs)-1].Variables), `"id":"`+want+`"`) {
				t.Errorf("%s: %v: exit %d %s", name, args, r.code, r.stderr)
			}
		}
	}
}
