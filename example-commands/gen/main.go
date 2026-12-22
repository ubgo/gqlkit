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
	"os"
	"path/filepath"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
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

// options are acme's filter, hooks and template.
func options() []commandgen.Option {
	return []commandgen.Option{
		// node(id) is Relay plumbing, not a command anyone types.
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
		commandgen.Hook(app),
		commandgen.Hook(names),
		commandgen.Hook(behaviour),
		commandgen.Templates(header),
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

// header replaces the built-in "header" block to give the generated
// package its doc comment.
const header = `{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} is acme's command list, generated by ../gen from the
// mockapi schema; commands.Mount mounts it under acme's root command.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`
