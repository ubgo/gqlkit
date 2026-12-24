// Package hand is blind test 7's hosting desk: cursor, offset and page lists,
// matrices, unions, a value every lookup needs, questions with conditions,
// switches that send words, files and a certificate. Its login is left out: the
// repository's secret check refuses the argument's name with a type or a value
// behind it.
package hand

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
		Config: hooks.Config(3, map[string]string{"Time": commandspec.ArgTime, "Day": commandspec.ArgDate, "Labels": commandspec.ArgJSON}),
		Opts:   []commandgen.Option{commandgen.Hook(names), commandgen.Hook(projects), commandgen.Hook(output), commandgen.Hook(arguments)},
	}}
}

func names(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "hand", Summary: "Projects and services of a small cloud"}
	var errs []error
	for field, name := range map[string]string{
		"me": "whoami", "projectBySlug": "project find", "projectResult": "project result", "activity": "activity", "find": "find", "latest": "latest",
		"healthMatrix": "health", "tags": "tags", "version": "version", "now": "now", "isFree": "project free", "quota": "quota", "usage": "usage",
		"logout": "logout", "scale": "service scale", "deploy": "service deploy", "rollback": "deploy rollback", "restart": "service restart",
		"invite": "invite", "setRoles": "user roles", "ackAlerts": "alert ack", "resetCounters": "counters reset", "uploadConfig": "config upload",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	for field, words := range map[string][]string{
		"user": {"login"}, "team": {"slug"}, "project": {"id"}, "projectBySlug": {"slug"}, "variable": {"key"}, "unsetVariables": {"keys..."}, "find": {"text"},
		"scale": {"service", "replicas"}, "deploy": {"service", "version"}, "rollback": {"deployId"}, "restart": {"services..."}, "deleteProject": {"id"},
		"archiveProject": {"id"}, "setRoles": {"login", "roles..."}, "ackAlerts": {"ids..."}, "logs": {"service"}, "restoreBackup": {"id"},
		"projects": {"teamSlug"}, "setVariable": {"key", "value"},
	} {
		errs = append(errs, m.Positional(m.Field(field), words...))
	}
	return errors.Join(errs...)
}

// projects fills every projectId from the slug in the app's own --project.
func projects(m *commandgen.Model) error {
	m.RootFlags = []string{"project"}
	if err := m.FillAll("projectId", "ProjectID"); err != nil {
		return err
	}
	for _, c := range m.Commands {
		if a := c.Arg("projectId"); a != nil {
			a.Flag = "project-id"
		}
	}
	return m.Document("ProjectID", "query($project: String!) { projectBySlug(slug: $project) { id } }")
}

func output(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "Whoami.token"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	m.Errors.Exact = map[string]int{
		"UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden, "NOT_FOUND": commandspec.ExitNotFound,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited, "INTERNAL_SERVER_ERROR": commandspec.ExitUnavailable,
	}
	hooks.Add(m, "service top", "Show the busiest services", commandspec.CustomSpec{Positional: []string{"SORT"}, Flags: map[string]*commandspec.CustomFlag{
		"every": {Type: commandspec.CustomFlagDuration, Doc: "refresh time", Short: "e"},
		"kind":  {Type: commandspec.CustomFlagList, Choices: []string{"cpu", "ram"}, Doc: "what to show"},
		"n":     {Type: commandspec.CustomFlagInt, Required: true, Doc: "how many"},
	}}).Output = &commandspec.CommandOutput{}
	m.Field("services").Output = &commandspec.CommandOutput{Columns: commandspec.Columns("name", "env", `UP=if .health == "OK" then "yes" else "no" end`, `CPU=.cpu // 0`, `PORTS=.ports // [] | map(tostring) | join(",")`)}
	c := m.Field("variables")
	c.Secrets = commandspec.SecretsShow
	c.Output = &commandspec.CommandOutput{
		FormatFlag: "format", FormatShort: "F", Columns: commandspec.Columns("key", "value"), Formats: []string{"json", "table", "dotenv", "shell"},
		Define: map[string]*commandspec.Format{
			"dotenv": {Kind: commandspec.FormatKeyValue, Key: "key", Value: "value"},
			"shell":  {Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: commandspec.KVShell},
		},
	}
	m.Field("resetCounters").Hidden = true
	// A group whose list is hidden runs nothing by itself.
	m.Field("teams").Hidden = true
	return errors.Join(
		hooks.Define(m, "names", hooks.Template("{{range .}}{{.name}}\n{{end}}"), "services"), hooks.Define(m, "names", hooks.Template("{{.name}}\n"), "user"),
		m.Page(m.Field("logs"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "next", Items: "lines"}),
		m.Page(m.Field("usage"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: "pages", Items: "rows"}),
	)
}

func arguments(m *commandgen.Model) error {
	c := m.Field("deleteProject")
	c.Confirm = &commandspec.Confirm{Message: "Delete {id}, keep backups {keepBackupsDays} days?", If: "Risky"}
	c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Field("rollback").Confirm = &commandspec.Confirm{Message: "Roll back {deployId}?"}
	m.Field("archiveProject").Arg("archived").Invert = &commandspec.Invert{Flag: "restore"}
	c = m.Field("setVariables")
	c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
	c.Confirm = &commandspec.Confirm{If: "Replaces", Message: "Replace all variables ({mode})?"}
	c = m.Field("setCertificate")
	c.Arg("tls.key").Secret, c.Arg("tls.cert").File = true, true
	a := m.Field("uploadConfig").Arg("content")
	a.File, a.Flag, a.Short = true, "file", "f"
	// The app has --project on every command.
	m.Field("usage").Arg("filter.project").Flag = "of-project"
	c = m.Field("deploys")
	c.Arg("limit").Default = 5
	a = c.Arg("since")
	a.Fill, a.Flag = &commandspec.Fill{Code: "WeekAgo"}, "since"
	m.Field("invite").Arg("role").Default = "guest"
	m.Field("setRoles").Confirm = &commandspec.Confirm{Message: "Give {login} the roles {roles}?", If: "MakesOwner"}
	m.Field("setPorts").Confirm = &commandspec.Confirm{Message: "Open {ports}?", If: "OpensTCP"}
	return nil
}
