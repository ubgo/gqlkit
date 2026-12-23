package commands

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A bare group runs its list command with that command's own flags, under
// the same names: `item -p demo --output csv` is `item list -p demo
// --output csv`, where --output is the API's argument. v0.1.2 gave the
// group only the runner's flags: -p was an unknown shorthand, and the
// group's --output was the runner's format flag, not the argument.
func TestBareGroupTakesTheListCommandsFlags(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Item { id: ID! } type Query { items(project: String!, output: String): [Item!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"project": {Short: "p"}}
			return m.Fill(m.Field("items"), "project", "project")
		}))
	e := newEnv(t, list)
	viaList := e.run("", "item", "list", "-p", "demo", "--output", "csv", "--dry-run")
	viaGroup := e.run("", "item", "-p", "demo", "--output", "csv", "--dry-run")
	if viaList.code != 0 || viaGroup.code != 0 || viaGroup.stdout != viaList.stdout {
		t.Errorf("the bare group differs from its list command:\nlist  %d %s %s\ngroup %d %s %s", viaList.code, viaList.stdout, viaList.stderr, viaGroup.code, viaGroup.stdout, viaGroup.stderr)
	}
	if got := dryVar(t, viaGroup, "output"); got != "csv" {
		t.Errorf("the group sent output %v, want the API's argument csv", got)
	}
	if r := e.run("", "item", "-p", "demo", "--cli-output", "yaml", "--dry-run"); r.code != 0 {
		t.Errorf("the group's runner output flag is not --cli-output: exit %d %s", r.code, r.stderr)
	}
}
