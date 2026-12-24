package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestANeedlessFlagIsRefusedWithTheReason (blind test 9, K11): a value's flag
// that only another value's fallback reads, two and three deep, where that
// fallback is not asked: exit 2, nothing sent, the same in a dry run, with
// what made the flag needless. TestARunFollowsItsPlan has every graph; here
// are the words, and what an app with an org, a team and a project does.
func TestANeedlessFlagIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `
type P { id: ID }
type Query { me: P teamOf(org: ID!): P boardOf(team: ID!): P proj(team: ID!, slug: String!): P two(team: ID!): P one(proj: ID!): P may(team: ID): P }
type Mutation { clear(team: ID!): Boolean wipe(board: ID!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{
			"org":   {Flag: commandspec.Ptr("org"), Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}},
			"team":  {Flag: commandspec.Ptr("team"), Fallback: &commandspec.Fallback{Query: "query($org: ID!) { teamOf(org: $org) { id } }", Pick: ".teamOf.id"}},
			"board": {Flag: commandspec.Ptr("board"), Fallback: &commandspec.Fallback{Query: "query($team: ID!) { boardOf(team: $team) { id } }", Pick: ".boardOf.id"}},
			"slug":  {Flag: commandspec.Ptr("slug")},
		}
		m.Arguments = map[string]*commandspec.ListBinding{"proj": {Resolve: &commandspec.Resolve{Uses: []string{"team", "slug"}, Query: "query($team: ID!, $slug: String!) { proj(team: $team, slug: $slug) { id } }", Pick: ".proj.id"}}}
		for _, f := range []string{"two", "one", "may", "clear", "wipe"} {
			c := m.Field(f)
			for _, a := range c.Args {
				a.Source = &commandspec.ArgSource{Value: a.Name}
				if a.Flag += "-id"; a.Name == "proj" {
					a.Source = &commandspec.ArgSource{Resolve: "proj"}
				}
			}
			if err := m.Rename(f, f); err != nil {
				return err
			}
		}
		return nil
	}))
	const app = "team=AT"
	for _, tc := range []struct{ line, app, want string }{
		{"clear --org O", app, "--org has nothing to fill: it only looks up team, which the app's settings give; leave --org out"},
		{"two --team T --org O", "", "--org has nothing to fill: it only looks up team, which is given itself; give one of the two"},
		{"two --team-id T --org O", "", "--org has nothing to fill: team is given itself; give one of the two"},
		{"wipe --board B --org O", "", "--org has nothing to fill: it only looks up board, which is given itself; give one of the two"},
		{"wipe --team T --org O", "", "--org has nothing to fill: it only looks up team, which is given itself; give one of the two"},
		{"wipe --org O", app, "--org has nothing to fill: it only looks up team, which the app's settings give; leave --org out"},
		{"one --org O --slug s", app, "--org has nothing to fill: it only looks up team, which the app's settings give"},
		{"one --slug s --team T --org O", "", "--org has nothing to fill: it only looks up team, which is given itself"},
		{"one --proj-id P --org O", "", "--org has nothing to fill: proj is given itself; give one of the two"},
		{"one --org O", app, "--org has nothing to fill: it only looks up team"},
		{"clear --org O", "", ""},
		{"wipe --org O", "", ""},
		{"wipe --team T", app, ""},
		{"one --org O --slug s", "", ""},
		{"may --org O", "none=1", "team is not set (its lookup found nothing); give it with --team"},
	} {
		for _, dry := range []bool{false, true} {
			e := newEnv(t, list)
			if name, v, ok := strings.Cut(tc.app, "="); ok {
				e.appValues[name] = v
			}
			for _, f := range []string{"me", "teamOf", "boardOf", "proj", "two", "one", "may"} {
				e.fake.on(f, `{"id":"`+f+`-1"}`)
			}
			if e.appValues["none"] != "" {
				if e.fake.on("teamOf", "null"); dry {
					continue // only the answer tells
				}
			}
			e.fake.on("clear", "true")
			e.fake.on("wipe", "true")
			args := strings.Fields(tc.line)
			if dry {
				args = append(args, "--dry-run")
			}
			r := e.run("", args...)
			reqs := e.fake.requests()
			switch {
			case tc.want == "" && (r.code != 0 || !strings.Contains(sentJSON(map[string]any{"all": reqs})+r.stdout, `"O"`) && strings.Contains(tc.line, " O")):
				t.Errorf("%v: exit %d, %v %s %s", args, r.code, reqs, r.stdout, r.stderr)
			case tc.want != "" && (r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, tc.want) || len(reqs) > 0 && tc.app != "none=1"):
				t.Errorf("%v: exit %d after %d requests, want 2 saying %q: %s", args, r.code, len(reqs), tc.want, r.stderr)
			}
		}
	}
}
