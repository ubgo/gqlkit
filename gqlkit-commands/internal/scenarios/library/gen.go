// Package library is blind test 2's app: relay and offset paging, a size
// argument named limit beside another, a three-level input with a secret
// field, aliases, hidden and removed commands, renamed and disabled runner
// flags, custom commands and every exit code.
package library

import (
	"errors"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitExpired is the app's own exit for a library card that ran out.
const exitExpired = 70

// env is a format some rows cannot fill: a name is no shell variable.
var env = hooks.Pairs(commandspec.KVShell, "name", "opens")

// Lists are the app's generated packages.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
			// --yes is --force on every command, and --json is off.
			Flags: map[string]commandspec.FlagSetting{commandspec.FlagYes: {Name: "force", Short: "f", Everywhere: true}, commandspec.FlagJSON: {Off: true}},
		},
		Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "ping" }), commandgen.Hook(hook), commandgen.RequireHelp(),
		},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "lib", Summary: "The library's API"}
	m.GroupSummaries = map[string]string{
		"book": "Books of the catalog", "branch": "Library branches", "loan": "Loans",
		"member": "Members", "catalog": "The catalog",
	}
	m.Groups = map[string][]string{"book": {"books", "b"}}
	m.Secrets.Fields = []string{"Member.apiKey"}
	m.Errors.Exact = map[string]int{"card_expired": exitExpired, "CONFLICT": commandspec.ExitConflict}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.Prefix = map[string]int{"auth.": commandspec.ExitUnauthenticated}
	m.Errors.Exits = map[string]string{strconv.Itoa(exitExpired): "card_expired"}
	added(m)
	return errors.Join(
		m.Edit("books", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			c.Output = &commandspec.CommandOutput{Columns: append(commandspec.Columns("id", "title", "genre", "year"), commandspec.ColumnFromFunc("AGE", "BookAge"))}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node", Max: 3})
		}),
		m.Edit("book", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("booksByIds", func(c *commandspec.Command) error { return m.Positional(c, "ids...") }),
		m.Edit("loans", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "items", Total: "total"})
		}),
		m.Edit("members", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"})
		}),
		m.Edit("member", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("stats", func(c *commandspec.Command) error { c.Hidden = true; return nil }),
		m.Edit("registerMember", func(c *commandspec.Command) error { c.Arg("phrase").Secret = true; return nil }),
		m.Edit("createBranch", func(c *commandspec.Command) error { c.Arg("input.adminToken").Secret = true; return nil }),
		m.Edit("deleteBranch", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete branch {id}?"}
			return m.Positional(c, "id")
		}),
		m.Edit("deleteLoan", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete loan {id}?"}
			return m.Positional(c, "id")
		}),
		m.Edit("renewLoans", func(c *commandspec.Command) error {
			c.NoFlags = []string{commandspec.FlagJQ}
			return errors.Join(m.Rename("renewLoans", "loan renew"), m.Positional(c, "id"))
		}),
		m.Rename("exportCatalog", "catalog export"),
		m.Rename("registerMember", "member register"),
		m.Rename("booksByIds", "book by-ids"),
		m.Rename("stats", "stats"),
		hooks.Define(m, "ids", *hooks.IDs(), "books", "members"),
		hooks.Define(m, "env", env, "branches"),
	)
}

// added are the commands written in Go.
func added(m *commandgen.Model) {
	m.Add(&commandspec.Command{
		Name: "loan stats", Kind: commandspec.KindCustom, Summary: "Count loans",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by":     {Type: commandspec.CustomFlagString, Doc: "count by", Required: true, Choices: []string{"status", "member"}},
			"status": {Type: commandspec.CustomFlagString, Doc: "only loans of this status"},
		}, DryRun: true},
		Output: &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"env": &env}},
	})
	m.Add(&commandspec.Command{
		Name: "book card", Kind: commandspec.KindCustom, Summary: "A book's card",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}, DryRun: true},
		Output: &commandspec.CommandOutput{},
	})
}
