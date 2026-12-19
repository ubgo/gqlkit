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
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
	m.Errors.Exact = map[string]int{"MOCK_FAILURE": 1, "UNAUTHENTICATED": 3, "FORBIDDEN": 4, "CONFLICT": 6, "RATE_LIMITED": 7}
	m.Errors.Segment = map[string]int{"NOT_FOUND": 5}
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
		m.Field(field).Name = name
	}
	for field, args := range map[string][]string{
		"todo": {"id"}, "user": {"id"}, "search": {"term"}, "sum": {"a", "b"},
		"requestHeader": {"name"}, "updateTodo": {"id"}, "deleteTodo": {"id"},
	} {
		if err := m.Positional(m.Field(field), args...); err != nil {
			return err
		}
	}
	return nil
}

// behaviour switches on what is never guessed from names: offset paging
// for todo list, confirmations, a secret argument and table columns.
func behaviour(m *commandgen.Model) error {
	todos := m.Field("todos")
	if err := m.Page(todos, commandspec.PagingOverride{Style: commandspec.PagingOffset}); err != nil {
		return err
	}
	todos.Output.Columns = columns("id", "text", "done", "priority", "USER=.user.name")

	page := m.Field("todosConnection")
	page.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: columns("id", "text", "done", "priority", "createdAt", "metadata")}

	m.Field("deleteTodo").Confirm = &commandspec.Confirm{Message: "Delete todo {id}?"}
	m.Field("completeAllTodos").Confirm = &commandspec.Confirm{Message: "Mark every todo done?"}

	message := m.Field("echo").Arg("message")
	message.Secret, message.Doc = true, "the message, read from stdin"
	return nil
}

// columns builds table columns from field names or "TITLE=.path".
func columns(specs ...string) []commandspec.Column {
	var out []commandspec.Column
	for _, s := range specs {
		if title, path, ok := strings.Cut(s, "="); ok {
			out = append(out, commandspec.Column{Title: title, Path: path})
			continue
		}
		out = append(out, commandspec.ColumnFromPath(s))
	}
	return out
}

// header replaces the built-in "header" block to give the generated
// package its doc comment.
const header = `{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} is acme's command list, generated by ../gen from the
// mockapi schema; commands.Mount mounts it under acme's root command.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`
