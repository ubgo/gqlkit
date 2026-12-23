package commands

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The hosting API's hidden values: a stored variable, the session's token,
// and the word a person types for a certificate's key.
const (
	round7Variable = "amber-finch"
	round7Session  = "granite-otter"
	round7Phrase   = "hazel-quarry"
)

// round7HandScenarios are hand: cursor, offset and page lists, matrices,
// unions, a value every lookup needs, questions with conditions, switches
// that send words, files and a certificate. Its login is left out: the
// repository's secret check refuses the argument's name with a type or a
// value behind it.
func round7HandScenarios() []*scenario {
	return []*scenario{{
		name: "round7-hand", app: "hand",
		cfg: commandgen.Config{
			Naming:       commandgen.Naming{Command: commandgen.GroupVerb()},
			Scalars:      map[string]string{"Time": commandspec.ArgTime, "Day": commandspec.ArgDate, "Labels": commandspec.ArgJSON},
			InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(3)},
		},
		opts: []commandgen.Option{
			commandgen.Hook(round7HandNames), commandgen.Hook(round7HandValues), commandgen.Hook(round7HandOutput), commandgen.Hook(round7HandArguments),
		},
		setup:      round7HandSetup,
		resolve:    round7HandResolve(),
		inSecrets:  map[string]string{"phrase": round7Phrase},
		outSecrets: map[string]string{"variable": round7Variable, "session": round7Session},
		token:      "tok-sentinel-r7a",
		steps:      round7HandSteps(),
	}}
}

func round7HandNames(m *commandgen.Model) error {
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

// round7HandValues fills every projectId from a project's slug.
func round7HandValues(m *commandgen.Model) error {
	m.Values = map[string]*commandspec.Value{"project": {Short: "p", Doc: "project slug", Default: commandspec.Ptr("web")}}
	m.Arguments = map[string]*commandspec.ListBinding{"projectId": {Resolve: &commandspec.Resolve{
		Uses: []string{"project"}, Query: `query($project: String!) { projectBySlug(slug: $project) { id } }`,
		Pick: ".projectBySlug.id // empty", NotFound: "no project {project}",
	}}}
	for _, c := range m.Commands {
		if a := c.Arg("projectId"); a != nil {
			a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: "projectId"}, true
			c.Values = append(c.Values, "project")
		}
	}
	return nil
}

func round7HandOutput(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "Whoami.token"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	m.Errors.Exact = map[string]int{
		"UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden, "NOT_FOUND": commandspec.ExitNotFound,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited, "INTERNAL_SERVER_ERROR": commandspec.ExitUnavailable,
	}
	m.Output.Formats = map[string]*commandspec.Format{"names": {Kind: commandspec.FormatLines, Path: ".name // .slug // .title // .key // .id"}}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "log", Commands: []string{"*"}}}
	m.Add(&commandspec.Command{
		Name: "service top", Kind: commandspec.KindCustom, Summary: "Show the busiest services", Values: []string{"project"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"sort"}, Flags: map[string]*commandspec.CustomFlag{
			"every": {Type: commandspec.CustomFlagDuration, Doc: "refresh time", Short: "e"},
			"kind":  {Type: commandspec.CustomFlagList, Choices: []string{"cpu", "ram"}, Doc: "what to show"},
			"n":     {Type: commandspec.CustomFlagInt, Required: true, Doc: "how many"},
		}},
	})
	m.Field("services").Output.Columns = commandspec.Columns("name", "env", `UP=if .health == "OK" then "yes" else "no" end`, `CPU=.cpu // 0`, `PORTS=.ports // [] | map(tostring) | join(",")`)
	c := m.Field("variables")
	c.Secrets = commandspec.SecretsShow
	c.Output = &commandspec.CommandOutput{
		FormatFlag: "format", FormatShort: "F", Columns: commandspec.Columns("key", "value"), Formats: []string{"json", "table", "dotenv", "shell"},
		Define: map[string]*commandspec.Format{
			"dotenv": {Kind: commandspec.FormatKeyValue, Key: ".key", Value: `.value // ""`},
			"shell":  {Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: commandspec.KVShell},
		},
	}
	m.Field("resetCounters").Hidden = true
	m.Field("logs").Arg("limit").Short = "n"
	return errors.Join(
		m.Page(m.Field("logs"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("usage"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: ".pages", Items: ".rows"}),
	)
}

func round7HandArguments(m *commandgen.Model) error {
	c := m.Field("deleteProject")
	c.Confirm = &commandspec.Confirm{Message: "Delete {id}, keep backups {keepBackupsDays} days?", When: ".purge or .keepBackupsDays < 7", Match: "id"}
	c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Field("rollback").Confirm = &commandspec.Confirm{}
	m.Field("archiveProject").Arg("archived").Invert = &commandspec.Invert{Flag: "restore"}
	c = m.Field("setVariables")
	c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
	c.Confirm = &commandspec.Confirm{When: `.mode == "replace"`, Message: "Replace all variables ({mode})?"}
	c = m.Field("setCertificate")
	c.Arg("tls.key").Secret, c.Arg("tls.cert").File = true, true
	a := m.Field("uploadConfig").Arg("content")
	a.File, a.Flag, a.Short = true, "file", "f"
	c = m.Field("deploys")
	c.Arg("since").Default, c.Arg("limit").Default = "7d", 5
	m.Field("invite").Arg("role").Default = "guest"
	return nil
}

func round7HandSetup(a *App, _ *scenRun) {
	a.Hook("log", func(*HookCtx) error { return nil })
	a.Wrap("project delete", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
	a.Handle("service top", func(c *Ctx) error {
		project, _, err := c.Value("project")
		if err != nil {
			return err
		}
		return c.Print(map[string]any{
			"project": project, "args": c.Args, "every": c.Flags.Duration("every").String(), "kind": c.Flags.Strings("kind"), "n": c.Flags.Int("n"),
		})
	})
}

// round7HandResolve is the made-up server, but for three things: a slug
// "nowhere" is no project, only a variable that is secret holds a secret,
// and usage has 130 rows.
func round7HandResolve() func(c *scenCall) any {
	fake := round7Fake("round7-hand", map[string]string{"Whoami.token": round7Session})
	return func(c *scenCall) any {
		switch {
		case c.Mode != "":
		case c.Field == "projectBySlug" && argStr(c.Args, "slug") == "nowhere":
			return nil
		case c.Field == "variables":
			return []any{
				obj{"key": "HOST", "value": "h.example.com", "secret": false, "env": "PROD"},
				obj{"key": "DOOR", "value": round7Variable, "secret": true, "env": "PROD"},
			}
		case c.Field == "variable":
			return obj{"key": "DOOR", "value": round7Variable, "secret": true, "env": "PROD"}
		case c.Field == "usage":
			size, page := argInt(c.Args, "perPage", 50), argInt(c.Args, "page", 1)
			all := make([]any, 130)
			for i := range all {
				all[i] = obj{"project": "web", "cpuHours": i + 1, "cost": "1.00", "day": "2026-12-01"}
			}
			return obj{"rows": window(all, (page-1)*size, size), "pages": (len(all) + size - 1) / size, "total": "130.00"}
		}
		return fake(c)
	}
}
