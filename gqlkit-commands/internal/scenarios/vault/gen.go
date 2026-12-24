// Package vault is an invented store of the variables of projects, shaped as
// such command lines are: a schema in five files that extend the same types,
// ids found from two root flags, an export in many formats, secrets that
// depend on a field, and programs run with the variables.
package vault

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	cfg := hooks.Config(1, map[string]string{"DateTime": commandspec.ArgTime})
	cfg.Schema = []string{"schema/*.graphql"}
	return []harness.List{{Config: cfg, Opts: []commandgen.Option{
		commandgen.Hook(names), commandgen.Hook(scope), commandgen.Hook(secrets), commandgen.Hook(arguments), commandgen.Hook(added), commandgen.RequireHelp(),
	}}}
}

func names(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "vault", Summary: "Variables of your projects"}
	m.Groups = map[string][]string{"var": {"vars"}}
	m.GroupSummaries = map[string]string{"var": "The variables of an environment", "key": "Access keys", "project": "Projects", "env": "Environments", "me": "You"}
	errs := hooks.Renames(m, map[string]string{
		"viewer": "whoami", "renameViewer": "me rename", "projects": "project list", "projectBySlug": "project get", "createProject": "project create", "archiveProject": "project archive",
		"environments": "env list", "deleteEnvironment": "env delete", "variables": "var list", "variable": "var get", "setVariable": "var set",
		"unsetVariables": "var unset", "importVariables": "var import", "exportVariables": "export", "changes": "history",
		"accessKeys": "key list", "createAccessKey": "key create", "revokeAccessKey": "key revoke",
	})
	for field, words := range map[string][]string{
		"renameViewer": {"name"}, "projectBySlug": {"slug"}, "createProject": {"input.slug"}, "variable": {"key"}, "setVariable": {"key"}, "unsetVariables": {"keys..."},
		"importVariables": {"text"}, "createAccessKey": {"name"}, "revokeAccessKey": {"id"},
	} {
		errs = append(errs, m.Positional(m.Field(field), words...))
	}
	return errors.Join(errs...)
}

// scope finds both ids with one request.
func scope(m *commandgen.Model) error {
	m.RootFlags = []string{"project", "env"}
	return errors.Join(
		m.Document("Scope", "query($slug: String!) { projectBySlug(slug: $slug) { id name environments { id name } } }"),
		m.FillAll("projectId", "ProjectID"), m.FillAll("environmentId", "EnvironmentID"),
	)
}

func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "AccessKey.token"}
	m.Secrets.Public = []string{"Change.value"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	m.Field("setVariable").Arg("value").Secret = true
	export, key := m.Field("exportVariables"), m.Field("createAccessKey")
	export.Secrets, export.Sensitive = commandspec.SecretsShow, true
	key.Secrets, key.Sensitive = commandspec.SecretsShow, true
	export.Output = &commandspec.CommandOutput{
		Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "shell", "json", "yaml", "table"}, Columns: commandspec.Columns("key", "value"),
		Define: hooks.KeyValues(map[string]string{"dotenv": commandspec.KVDotenv, "shell": commandspec.KVShell, "json": commandspec.KVJSON, "yaml": commandspec.KVYAML}),
	}
	m.Field("variables").Output = &commandspec.CommandOutput{Columns: commandspec.Columns("key", "value", `KIND=if .secret then "secret" else "plain" end`)}
	return nil
}

func arguments(m *commandgen.Model) error {
	where := map[string]string{"project": "ProjectName", "environment": "EnvironmentName"}
	load := m.Field("importVariables")
	load.Arg("text").File = true
	load.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "REPLACE", False: "MERGE"}
	load.Arg("quiet").Invert = &commandspec.Invert{Flag: "report"}
	load.Confirm = &commandspec.Confirm{Message: "Replace every variable of {environment} in {project}?", If: "Replaces", With: where}
	m.Field("archiveProject").Arg("archived").Invert = &commandspec.Invert{Flag: "restore"}
	m.Field("deleteEnvironment").Confirm = &commandspec.Confirm{Message: "Delete {environment} of {project}?", With: where, Risky: true}
	m.Field("unsetVariables").Confirm = &commandspec.Confirm{Message: "Remove {keys} from {environment}?", With: map[string]string{"environment": "EnvironmentName"}}
	m.Field("createProject").Arg("input.color").Default = "GREEN"
	for field, args := range map[string]map[string]string{
		"renameViewer": {"name": "the new name"}, "createProject": {"input.slug": "the short name", "input.name": "the long name", "input.color": "the color of its first environment"},
		"projectBySlug": {"slug": "the short name"}, "archiveProject": {"archived": "bring it back"}, "changes": {"since": "no older ones", "first": "how many"},
		"variables": {"prefix": "keys that start so"}, "variable": {"key": "the key"}, "setVariable": {"key": "the key", "value": "the value", "secret": "hide the value"}, "unsetVariables": {"keys": "the keys"},
		"importVariables": {"text": "a dotenv file", "mode": "remove what the file has not", "quiet": "say what was changed"}, "createAccessKey": {"name": "what it is for", "role": "what it may do"}, "revokeAccessKey": {"id": "the id of the key"},
	} {
		for name, doc := range args {
			m.Field(field).Arg(name).Doc = doc
		}
	}
	return nil
}

func added(m *commandgen.Model) error {
	hooks.Add(m, "run", "Run a program with the variables", commandspec.CustomSpec{
		Passthrough: true, Flags: map[string]*commandspec.CustomFlag{"only": {Type: commandspec.CustomFlagList, Doc: "give it only these keys"}},
	})
	hooks.Add(m, "compose", "Run a service with the variables", commandspec.CustomSpec{
		Passthrough: true, Positional: []string{"FILE", "[SERVICE]"}, DryRun: true, Flags: map[string]*commandspec.CustomFlag{"detach": {Type: commandspec.CustomFlagBool, Short: "d", Doc: "do not wait"}},
	})
	hooks.Add(m, "status", "Show the project and environment in use", commandspec.CustomSpec{}).Output = &commandspec.CommandOutput{}
	return nil
}
