// Command gen writes acme's commands into package cmdlist.
// Run it with `go run ./gen` after the schema or this file changes.
package main

// ds:def id=startgen-fwnepj7d span=+25
import (
	"errors"
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func main() {
	sum, err := commandgen.Generate(config, options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// config says where the schema is, where the code goes and how commands
// are named: "noun verb" (createTodo is "todo create").
var config = commandgen.Config{
	Schema:  []string{"schema.graphqls"},
	Output:  "cmdlist",
	Package: "cmdlist",
	Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
}

// keep is the operations that become commands.
// ds:def id=starthook-9cpjyaxd span=+31
var keep = map[string]bool{"todo": true, "todos": true, "users": true, "createTodo": true, "updateTodo": true, "deleteTodo": true, "requestHeader": true}

// options are the filter (which fields become commands) and the hook.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return keep[op.Name] }),
		commandgen.Hook(shape),
	}
}

// shape names the app, takes ids as words, pages todo list, asks before todo
// delete and names requestHeader, which has no verb.
func shape(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	for field, arg := range map[string]string{"todo": "id", "updateTodo": "id", "deleteTodo": "id", "requestHeader": "name"} {
		if err := m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, arg) }); err != nil {
			return err
		}
	}
	return errors.Join(
		m.Rename("requestHeader", "request-header"),
		m.Edit("todos", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{
				Style: commandspec.PagingOffset, Limit: "pagination.limit", Offset: "pagination.offset",
			})
		}),
		m.Edit("deleteTodo", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete todo {id}?"}
			return nil
		}),
	)
}
