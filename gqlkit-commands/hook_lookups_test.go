package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestHooksOnLookupsOnlyOrNever (class guard, I34 of blind test 7): every
// kind of glob × chosen or excluded × before and after hooks, on a command
// whose value has a fallback query and whose argument has a lookup. The
// hook runs on exactly the requests whose name the glob matches. Before,
// the documented names "lookup" and "resolve <key>" were refused as globs
// that match no command, so a hook ran on every lookup or, by listing
// each command, on none.
func TestHooksOnLookupsOnlyOrNever(t *testing.T) {
	t.Parallel()
	const lookup, resolve, command = "lookup", "resolve projectId", "item get"
	all := []string{lookup, resolve, command}
	for _, tc := range []struct {
		glob string
		on   []string
	}{
		{"*", all},
		{"lookup", []string{lookup}},
		{"look*", []string{lookup}},
		{"resolve *", []string{resolve}},
		{"resolve projectId", []string{resolve}},
		{"item *", []string{command}},
	} {
		for _, exclude := range []bool{false, true} {
			for _, before := range []bool{false, true} {
				glob, want := tc.glob, tc.on
				if exclude {
					glob = "!" + glob
					want = slices.DeleteFunc(slices.Clone(all), func(n string) bool { return slices.Contains(tc.on, n) })
				}
				refs := []commandspec.HookRef{{Hook: "audit", Commands: []string{glob}}}
				res, err := buildWith(t, `type Query { item(projectId: ID!, team: String): Item team: String projects(team: String): [Item!] }
type Item { id: ID! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					if before {
						m.Hooks.Before = refs
					} else {
						m.Hooks.After = refs
					}
					m.Values = map[string]*commandspec.Value{"team": {Fallback: &commandspec.Fallback{Query: "query { team }", Pick: ".team"}}}
					m.Arguments = map[string]*commandspec.ListBinding{"projectId": {Resolve: &commandspec.Resolve{Uses: []string{"team"}, Query: "query($team: String) { projects(team: $team) { id } }", Pick: ".projects[0].id"}}}
					m.Field("item").Arg("projectId").Source = &commandspec.ArgSource{Resolve: "projectId"}
					return m.Rename("item", command)
				}))
				if err != nil {
					t.Errorf("%q: %v", glob, err)
					continue
				}
				e := newEnv(t, listJSON(t, res.Model.List))
				e.fake.on("team", `"red"`)
				e.fake.on("projects", `[{"id":"p1"}]`)
				e.fake.on("item", `{"id":"i1"}`)
				var saw []string
				e.setup = func(a *App) {
					a.Hook("audit", func(h *HookCtx) error { saw = append(saw, h.Command); return nil })
				}
				if r := e.run("", "item", "get"); r.code != 0 || !slices.Equal(saw, want) {
					t.Errorf("%q, before %v: exit %d, the hook ran on %q, want %q %s", glob, before, r.code, saw, want, r.stderr)
				}
			}
		}
	}
}

// TestALookupGlobMayNotBeMisspelt: a name no lookup has still fails.
func TestALookupGlobMayNotBeMisspelt(t *testing.T) {
	t.Parallel()
	for _, glob := range []string{"lookups", "resolve", "resolve nope", "!resolve *"} {
		_, err := buildWith(t, "type Query { item(id: ID!): String }", commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{glob}}}
			return nil
		}))
		if err == nil || !strings.Contains(err.Error(), "matches no command") {
			t.Errorf("%q: %v", glob, err)
		}
	}
}
