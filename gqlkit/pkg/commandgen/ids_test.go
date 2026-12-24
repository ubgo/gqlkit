package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// idsSDL is a schema whose ids are scalars of their own.
const idsSDL = `
scalar ProjectID
scalar WorkspaceID
type Project { id: ProjectID! workspace: WorkspaceID others: [ProjectID!]! near: [ProjectID] }
input Move { to: WorkspaceID! from: WorkspaceID = "w0" with: [ProjectID!] deep: Deep }
input Deep { id: ProjectID = "p0" }
type Query { project(id: ProjectID!, workspaceId: WorkspaceID!): Project projects(ids: [ProjectID!], in: WorkspaceID = "w1", some: [[ProjectID!]!]): [Project!]! }
type Mutation { move(id: ProjectID!, input: Move!, note: ProjectID): ProjectID! }
`

// TestScalarsAreTypes: a scalar Config.Scalars reads as text is a Go type, so
// a function that gives a project's id cannot fill a workspace's.
func TestScalarsAreTypes(t *testing.T) {
	t.Parallel()
	m, err := front(t, idsSDL, Config{Scalars: map[string]string{"ProjectID": commandspec.ArgString, "WorkspaceID": commandspec.ArgString}}, Hook(func(m *Model) error {
		return steps(m.FillAll("workspaceId", "Workspace"), m.Fill(m.Field("move"), "input.to", "Workspace"))
	}))
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for _, f := range []*goFile{m.g.settled.typesFile(), m.g.settled.mountFile()} {
		b, err := f.source()
		if err != nil {
			t.Fatal(err)
		}
		text += strings.Join(strings.Fields(string(b)), " ")
	}
	for _, want := range []string{
		"type ProjectID string", "type WorkspaceID string", "Workspace func(*commands.Ctx) (WorkspaceID, error)",
		"ID ProjectID `json:\"id\"` WorkspaceID WorkspaceID `json:\"workspaceId\"`", "With commands.Opt[[]ProjectID]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the generated types lack %s:\n%s", want, text)
		}
	}
}
