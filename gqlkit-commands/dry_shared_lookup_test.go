package commands

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestADryRunListsASharedQueryOnce (blind test 9, K12): two values and a list
// lookup whose queries are one document × how many of them a command needs × a
// document that reads a value and one that reads none: the dry run lists as
// many lookups as the run sends (one for all the values), with the same
// variables.
func TestADryRunListsASharedQueryOnce(t *testing.T) {
	t.Parallel()
	for _, query := range []string{"{ me { id key } }", `query($at: ID) { me(at: $at) { id key } }`} {
		list := genListWith(t, `
type P { id: ID key: ID }
type Query { me(at: ID): P one(org: ID!): P two(org: ID!, team: ID!): P all(org: ID!, team: ID!, proj: ID!): P }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{
				"at":   {Flag: commandspec.Ptr(""), Default: commandspec.Ptr("here")},
				"org":  {Flag: commandspec.Ptr("org"), Fallback: &commandspec.Fallback{Query: query, Pick: ".me.id"}},
				"team": {Flag: commandspec.Ptr("team"), Fallback: &commandspec.Fallback{Query: query, Pick: ".me.key"}},
			}
			m.Arguments = map[string]*commandspec.ListBinding{"proj": {Resolve: &commandspec.Resolve{Query: query, Pick: ".me.id"}}}
			for _, f := range []string{"one", "two", "all"} {
				if err := m.Rename(f, f); err != nil {
					return err
				}
				for _, a := range m.Field(f).Args {
					if a.Source = (&commandspec.ArgSource{Value: a.Name}); a.Name == "proj" {
						a.Source = &commandspec.ArgSource{Resolve: "proj"}
					}
				}
			}
			return nil
		}))
		for _, command := range []string{"one", "two", "all"} {
			var sent, listed []string
			for _, dry := range []bool{false, true} {
				e := newEnv(t, list)
				e.fake.on("me", `{"id":"i","key":"k"}`)
				e.fake.on(command, `{"id":"p"}`)
				args := []string{command}
				if dry {
					args = append(args, "--dry-run")
				}
				r := e.run("", args...)
				if r.code != 0 {
					t.Fatalf("%v: exit %d: %s", args, r.code, r.stderr)
				}
				if reqs := e.fake.requests(); !dry {
					for _, q := range reqs[:len(reqs)-1] {
						sent = append(sent, q.Query+sentJSON(q.Variables))
					}
					continue
				}
				var out struct {
					Lookups []struct {
						Document  string
						Variables map[string]any
					}
				}
				if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
					t.Fatal(err)
				}
				for _, l := range out.Lookups {
					listed = append(listed, l.Document+sentJSON(l.Variables))
				}
			}
			if command != "all" && len(sent) != 1 || fmt.Sprint(listed) != fmt.Sprint(sent) {
				t.Errorf("%s: sent the lookups %v, the dry run lists %v", command, sent, listed)
			}
		}
	}
}
