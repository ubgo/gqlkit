// Package ties is blind test 8's app of what fills an argument: the app, a
// lookup, a lookup through another, and a secret.
package ties

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{Scalars: map[string]string{"Blob": commandspec.ArgJSON, "Time": commandspec.ArgTime}},
		Opts:   []commandgen.Option{commandgen.Hook(workspaces), commandgen.Hook(lookups), commandgen.Hook(facts)},
	}}
}

// workspaces fills every workspaceId, which stands in arguments and in fields
// of objects that may be left out.
func workspaces(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "ties", Summary: "What fills an argument"}
	m.RootFlags = []string{"project", "team", "workspace"}
	m.Field("count").Arg("n").Flag = "count"
	return errors.Join(
		m.Document("OwnKey", "query { currentKey { workspaceId } }"),
		m.FillAll("workspaceId", "WorkspaceID"), m.Fill(m.Field("todosIn"), "filter.workspaceId", "WorkspaceID"), m.Fill(m.Field("todosBy"), "filter.workspaceId", "WorkspaceID"),
		m.Fill(m.Field("todosFor"), "filter.workspaceId", "WorkspaceID"),
		m.Page(m.Field("tasks"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
	)
}

// lookups fill each projectId from a slug, one through the workspace and one
// through a team.
func lookups(m *commandgen.Model) error {
	m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id}?", If: "IsLast"}
	return errors.Join(
		m.Document("ProjectBySlug", "query($workspace: ID!, $project: String!) { project(workspaceId: $workspace, slug: $project) { id } }"),
		m.Fill(m.Field("tasks"), "projectId", "ProjectID"), m.Fill(m.Field("tasksReq"), "projectId", "ProjectID"), m.Fill(m.Field("drop"), "projectId", "ProjectID"),
		m.Fill(m.Field("teamTasks"), "projectId", "TeamProjectID"), m.Fill(m.Field("purgeTasks"), "projectId", "TeamProjectID"),
	)
}

// facts fill an argument from what the API says: a file's text, JSON, a secret.
func facts(m *commandgen.Model) error {
	m.Field("upload").Arg("body").File = true
	for _, field := range []string{"signIn", "signInB"} {
		m.Field(field).Arg("pin").Secret, m.Field(field).Arg("user").Short = true, "u"
	}
	hooks.Add(m, "who", "Say which workspace", commandspec.CustomSpec{})
	return errors.Join(
		m.Document("Path", "query { facts { path } }"), m.Document("Word", "query { facts { word } }"),
		m.Fill(m.Field("upload"), "body", "PathFact"), m.Fill(m.Field("store"), "blob", "BlobFact"),
		m.Fill(m.Field("say"), "text", "PathFact"), m.Fill(m.Field("seal"), "word", "WordFact"),
	)
}
