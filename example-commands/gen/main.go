// Command gen writes acme's command list (package cmdlist) from the mockapi
// schema. Run it from example-commands with `go run ./gen` (task
// example-commands:generate) after changing this file or the schema.
//
// It shows the three ways to shape the generated commands: a Filter (drop
// the Relay node query), hooks (names, positional arguments, paging,
// confirmations, a secret argument, a custom command, error codes) and a
// template override (the package comment of the generated file).
package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ds:def id=thecall-74qrwg3s span=+22
func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// options are acme's filter, hooks and template.
func options() []commandgen.Option {
	return []commandgen.Option{
		// node(id) is Relay plumbing, not a command anyone types.
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
		commandgen.Hook(app),
		commandgen.Hook(names),
		commandgen.Hook(behaviour),
		commandgen.Hook(inputs),
		commandgen.Hook(errorCodes),
		commandgen.Templates(header),
	}
}

// config is acme's generator config; root is the example-commands folder.
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "../mockapi/graph/schema.graphqls")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Metadata": commandspec.ArgJSON},
		// "todo create", "user list": the noun is the group.
		Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
	}
}

// app sets the list-wide settings: the name and summary describe and
// llms.txt show, the error codes the mock API answers (fail --code CODE
// answers with any of them, so every exit can be shown), the trace hook
// and the custom command.
func app(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	m.Errors.Exact = map[string]int{
		"MOCK_FAILURE": commandspec.ExitAPIError, "UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited,
	}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "trace", Commands: []string{"*"}}}
	m.Add(&commandspec.Command{
		Name: "todo stats", Kind: commandspec.KindCustom,
		Summary:  "Count open and done todos",
		Doc:      "Reads every todo (all pages) and prints how many are open and done, per user.",
		Examples: []string{"acme todo stats", "acme todo stats --by-user -o yaml"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by-user": {Type: commandspec.CustomFlagBool, Doc: "count per user"},
		}},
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
	confirm := func(field, message string) error {
		return m.Edit(field, func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: message}
			return nil
		})
	}
	return errors.Join(
		m.Edit("todos", func(c *commandspec.Command) error {
			if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset}); err != nil {
				return err
			}
			c.Output.Columns = commandspec.Columns("id", "text", "done", "priority", "USER=.user.name")
			return nil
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
	)
}

// inputs shapes how arguments become flags: a file argument, an
// inverted switch, a default the app sends, a short flag, a flag kept out
// of help, and list flags that also split at commas.
// ds:def id=inputs-5a9zjvkd
func inputs(m *commandgen.Model) error {
	// --tags docs,demo is two tags (by default only enum lists split).
	m.Flags.Lists.Comma = commandspec.CommaAll
	return errors.Join(
		m.Edit("updateTodo", func(c *commandspec.Command) error {
			text := c.Arg("input.text")
			text.File, text.Flag, text.Doc = true, "text-file", "the new text, read from a file"
			return nil
		}),
		m.Edit("todos", func(c *commandspec.Command) error {
			// The runner reads the argument's Flag; Invert.Flag only
			// records it, so both are set.
			done := c.Arg("filter.done")
			done.Invert, done.Flag, done.Doc = &commandspec.Invert{Flag: "open"}, "open", "only todos not done"
			return nil
		}),
		m.Edit("upsertUser", func(c *commandspec.Command) error {
			// A default a hook sets is sent (the generator sets
			// SendDefault); the schema's USER was only shown.
			c.Arg("role").Default = "GUEST"
			c.Arg("name").Short = "n"
			// --id still updates a user; help shows only what a new
			// user needs.
			c.Arg("id").HiddenFlag = true
			return nil
		}),
	)
}

// exitWrongEndpoint is acme's own exit code: the address answered, but
// with no GraphQL API behind it (HTTP 404).
const exitWrongEndpoint = 70

// errorCodes maps what the mock API cannot say in a GraphQL error: an HTTP
// status to an app exit code with its name, and friendlier messages.
// ds:def id=errorcodes-acz8vdjd
func errorCodes(m *commandgen.Model) error {
	// Setting Errors.HTTP replaces the default map, so start from it.
	m.Errors.HTTP = maps.Clone(commandspec.DefaultHTTPExits)
	m.Errors.HTTP["404"] = exitWrongEndpoint
	m.Errors.Exits = map[string]string{strconv.Itoa(exitWrongEndpoint): "wrong_endpoint"}
	m.Errors.Messages = map[string]string{
		"wrong_endpoint": "no GraphQL API at this address ({message}); check --host or ACME_HOST",
		"RATE_LIMITED":   "the API is busy, try again in a minute ({message})",
	}
	return nil
}

// noAgents turns off describe and api graphql: for an app that publishes
// no agent surface. acme keeps both; the test builds this variant.
// ds:def id=noagents-hw4jmegh
func noAgents(m *commandgen.Model) error {
	m.Agents.Describe = commandspec.Ptr(false)
	m.Agents.RawAPI = commandspec.Ptr(false)
	return nil
}

// adminSwitch gives user upsert a switch instead of --role: --admin sends
// ADMIN and --admin=false USER; without the flag the default is sent, as
// for any argument. acme keeps --role; the test builds this variant.
// ds:def id=adminswitch-nfgm6yc6
func adminSwitch(m *commandgen.Model) error {
	return m.Edit("upsertUser", func(c *commandspec.Command) error {
		role := c.Arg("role")
		role.Bool, role.Flag = &commandspec.BoolMap{Flag: "admin", True: "ADMIN", False: "USER"}, "admin"
		role.Doc = "make the user an admin"
		return nil
	})
}

// header replaces the built-in "header" block to give the generated
// package its doc comment.
// ds:def id=header-686qr8zv
const header = `{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} is acme's command list, generated by ../gen from the
// mockapi schema; commands.Mount mounts it under acme's root command.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`
