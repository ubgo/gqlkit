// Command gen writes acme's commands (package cmdlist) from the mockapi
// schema. Run it from examples/commands/acme with `go run ./gen` (task
// examples:commands:acme:generate) after changing this file or the schema.
//
// It shows a Filter (drop the Relay node query) and hooks for names, words,
// paging, confirmations, a secret argument, flags, a command written in Go and
// error codes.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ds:def id=thecall-74qrwg3s span=+21
func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// options are acme's filter and hooks.
func options() []commandgen.Option {
	return []commandgen.Option{
		// node(id) is Relay plumbing, not a command anyone types.
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
		commandgen.Hook(app),
		commandgen.Hook(names),
		commandgen.Hook(behaviour),
		commandgen.Hook(inputs),
		commandgen.Hook(errorCodes),
	}
}

// config is acme's generator config; root is the examples/commands/acme folder.
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "../../../mockapi/graph/schema.graphqls")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Metadata": commandspec.ArgJSON},
		// "todo create", "user list": the noun is the group.
		Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
	}
}

// app sets the name and summary describe and llms.txt show, the flag of the
// root that acme's Go reads, and the command written in Go.
func app(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	m.Add(&commandspec.Command{
		Name:     "todo stats",
		Summary:  "Count open and done todos",
		Doc:      "Reads every todo (all pages) and prints how many are open and done, per user.",
		Examples: []string{"acme todo stats", "acme todo stats --by-user -o yaml"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, DryRun: true, Flags: map[string]*commandspec.CustomFlag{
			"by-user": {Type: commandspec.CustomFlagBool, Doc: "count per user"},
		}},
		Output: &commandspec.CommandOutput{},
	})
	return nil
}

// names renames the commands GroupVerb cannot name well and makes ids
// and terms positional.
func names(m *commandgen.Model) error {
	for field, name := range map[string]string{
		"todosConnection": "todo page", "ping": "ping", "fail": "fail", "search": "search", "echo": "echo",
		"sum": "sum", "serverInfo": "server-info", "requestHeader": "request-header",
		"upsertUser": "user upsert", "completeAllTodos": "todo complete-all",
	} {
		// Rename fails on a field the schema no longer has, naming it.
		if err := m.Rename(field, name); err != nil {
			return err
		}
	}
	for field, args := range map[string][]string{
		"todo": {"id"}, "user": {"id"}, "search": {"term"}, "sum": {"a", "b"},
		"requestHeader": {"name"}, "updateTodo": {"id"}, "deleteTodo": {"id"},
	} {
		if err := m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }); err != nil {
			return err
		}
	}
	return nil
}

// behaviour switches on what is never guessed from names: offset paging
// for todo list, confirmations, a secret argument and table columns.
// ds:def id=behaviour-smk5f986
func behaviour(m *commandgen.Model) error {
	m.Mutation("deleteTodo").Confirm = &commandspec.Confirm{Message: "Delete todo {id}?"}
	m.Mutation("completeAllTodos").Confirm = &commandspec.Confirm{Message: "Mark every todo done?"}
	return errors.Join(
		m.Edit("todos", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "text", "done", "priority", "USER=.user.name")}
			return m.Page(c, commandspec.PagingSpec{
				Style: commandspec.PagingOffset, Limit: "pagination.limit", Offset: "pagination.offset",
			})
		}),
		m.Edit("todosConnection", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "text", "done", "priority", "createdAt", "metadata")}
			return nil
		}),
		m.Edit("echo", func(c *commandspec.Command) error {
			message := c.Arg("message")
			message.Secret, message.Doc = true, "the message, read from stdin"
			return nil
		}),
	)
}

// inputs shapes how arguments become flags: a file argument, an inverted
// switch, a default that is sent, a short flag, and list flags that also split
// at commas.
// ds:def id=inputs-5a9zjvkd
func inputs(m *commandgen.Model) error {
	// --tags docs,demo is two tags (by default only enum lists split).
	m.Flags.Lists.Comma = commandspec.CommaAll
	text := m.Mutation("updateTodo").Arg("input.text")
	text.File, text.Flag, text.Doc = true, "text-file", "the new text, read from a file"
	// A default a hook sets is sent; the schema's own (USER) is only shown, the
	// server applies it.
	user := m.Mutation("upsertUser")
	user.Arg("role").Default, user.Arg("name").Short = "GUEST", "n"
	return m.Edit("todos", func(c *commandspec.Command) error {
		// --open sends done: false.
		done := c.Arg("filter.done")
		done.Invert, done.Doc = &commandspec.Invert{Flag: "open"}, "only todos not done"
		return nil
	})
}

// exitWrongEndpoint is acme's own exit code: the address answered, but
// with no GraphQL API behind it (HTTP 404).
const exitWrongEndpoint = 70

// errorCodes maps the API's error codes, and an HTTP status, to exit codes.
// fail --code CODE answers with any code, so every exit can be shown.
// ds:def id=errorcodes-acz8vdjd
func errorCodes(m *commandgen.Model) error {
	m.Errors.Exact = map[string]int{
		"UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited,
	}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound} // in any part of a dotted code
	m.Errors.HTTP = map[string]int{"404": exitWrongEndpoint}
	m.Errors.Exits = map[string]string{strconv.Itoa(exitWrongEndpoint): "wrong_endpoint"}
	return nil
}
