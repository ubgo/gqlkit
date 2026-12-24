// Package users is blind test 1's app: users and teams, offset paging whose
// page size is the API's limit, confirmations, secrets in and out, a custom
// command and every exit code.
package users

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the app's generated packages.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
			Flags:   map[string]commandspec.FlagSetting{commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagNoHeaders: {Name: "bare"}},
		},
		Opts: []commandgen.Option{commandgen.Hook(hook), commandgen.RequireHelp()},
	}}
}

// hook is the app's generator hook.
func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Users and teams"}
	m.GroupSummaries = map[string]string{
		"user": "Read and change users", "team": "Read and delete teams", "report": "Daily reports",
		"user-count": "Count users",
	}
	m.Secrets.Fields = []string{"User.apiKey"}
	m.Errors.Segment = map[string]int{"FORBIDDEN": commandspec.ExitForbidden, "NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.Exact = map[string]int{"SLOW_DOWN": commandspec.ExitRateLimited}
	m.Add(&commandspec.Command{
		Name: "user stats", Kind: commandspec.KindCustom, Summary: "Count users per role",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by": {Type: commandspec.CustomFlagString, Doc: "count by", Choices: []string{"role", "domain"}},
		}, DryRun: true},
		Output: &commandspec.CommandOutput{},
	})
	return errors.Join(
		m.Rename("setApiKey", "user set-key"),
		m.Rename("dailyReport", "report daily"),
		m.Edit("users", func(c *commandspec.Command) error {
			c.Arg("createdAfter").Flag = "since"
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "items", Total: "totalCount"})
		}),
		m.Edit("user", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("deleteUser", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete user {id}?"}
			return m.Positional(c, "id")
		}),
		m.Edit("deleteTeam", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete team {slug}?"}
			return m.Positional(c, "slug")
		}),
		m.Edit("setApiKey", func(c *commandspec.Command) error { c.Arg("key").Secret = true; return nil }),
		m.Edit("createUser", func(c *commandspec.Command) error {
			c.Arg("input.phrase").Secret, c.Arg("input.phones").Doc = true, "the phones"
			return nil
		}),
		hooks.Define(m, "keys", *hooks.IDs(), "users"),
		hooks.Define(m, "apikeys", hooks.Template("{{range .}}{{.apiKey}}\n{{end}}"), "users"),
		hooks.Define(m, "card", hooks.Template("{{.name}} has key {{.apiKey}}\n"), "user"),
		hooks.Define(m, "env", hooks.Pairs("", "id", "apiKey"), "users", "user"),
	)
}
