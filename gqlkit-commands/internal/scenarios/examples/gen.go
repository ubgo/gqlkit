// Package examples is the acme example as its README runs it, which blind
// test 4 followed line by line.
package examples

import (
	"errors"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitWrongEndpoint is the example's own exit (HTTP 404).
const exitWrongEndpoint = 70

// Lists are the app's generated packages.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Metadata": commandspec.ArgJSON},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		},
		Opts: []commandgen.Option{commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }), commandgen.Hook(hook)},
	}}
}

// hook is the acme example's generator settings
// (examples/commands/acme/gen/main.go: app, names, behaviour, inputs and
// errorCodes).
func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	m.Errors.Exact = map[string]int{
		"MOCK_FAILURE": commandspec.ExitAPIError, "UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited,
	}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.HTTP = map[string]int{"404": exitWrongEndpoint}
	m.Errors.Exits = map[string]string{strconv.Itoa(exitWrongEndpoint): "wrong_endpoint"}
	m.Add(&commandspec.Command{
		Name: "todo stats", Kind: commandspec.KindCustom, Summary: "Count open and done todos",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by-user": {Type: commandspec.CustomFlagBool, Doc: "count per user"},
		}, DryRun: true},
		Output: &commandspec.CommandOutput{},
	})
	m.Flags.Lists.Comma = commandspec.CommaAll
	return errors.Join(names(m), arguments(m))
}

func names(m *commandgen.Model) error {
	var errs []error
	for field, name := range map[string]string{
		"todosConnection": "todo page", "ping": "ping", "fail": "fail", "search": "search", "echo": "echo",
		"sum": "sum", "serverInfo": "server-info", "requestHeader": "request-header",
		"upsertUser": "user upsert", "completeAllTodos": "todo complete-all",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	for field, args := range map[string][]string{
		"todo": {"id"}, "user": {"id"}, "search": {"term"}, "sum": {"a", "b"},
		"requestHeader": {"name"}, "updateTodo": {"id"}, "deleteTodo": {"id"},
	} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }))
	}
	return errors.Join(errs...)
}

func arguments(m *commandgen.Model) error {
	confirm := func(field, message string) error {
		return m.Edit(field, func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{Message: message}; return nil })
	}
	return errors.Join(
		m.Edit("todos", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "text", "done", "priority", "USER=.user.name")}
			done := c.Arg("filter.done")
			done.Invert, done.Doc = &commandspec.Invert{Flag: "open"}, "only todos not done"
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "pagination.limit", Offset: "pagination.offset"})
		}),
		m.Edit("todosConnection", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "text", "done", "priority", "createdAt", "metadata")}
			return nil
		}),
		confirm("deleteTodo", "Delete todo {id}?"),
		confirm("completeAllTodos", "Mark every todo done?"),
		m.Edit("echo", func(c *commandspec.Command) error {
			message := c.Arg("message")
			message.Secret, message.Doc = true, "the message, read from stdin"
			return nil
		}),
		m.Edit("updateTodo", func(c *commandspec.Command) error {
			text := c.Arg("input.text")
			text.File, text.Flag, text.Doc = true, "text-file", "the new text, read from a file"
			return nil
		}),
		m.Edit("upsertUser", func(c *commandspec.Command) error {
			c.Arg("role").Default = "GUEST"
			c.Arg("name").Short = "n"
			return nil
		}),
	)
}
