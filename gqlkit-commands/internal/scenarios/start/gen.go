// Package start is the app of the getting-started guide, as blind test 3
// built it: every setting at its default.
package start

import (
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the app's generated packages.
func Lists() []harness.List {
	kept := []string{"todo", "todos", "users", "createTodo", "updateTodo", "deleteTodo", "requestHeader"}
	return []harness.List{{
		Config: commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
		Opts:   []commandgen.Option{commandgen.Filter(func(op *commandgen.Operation) bool { return slices.Contains(kept, op.Name) }), commandgen.Hook(hook)},
	}}
}

// hook is the getting-started guide's hook.
func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	for field, arg := range map[string]string{"todo": "id", "updateTodo": "id", "deleteTodo": "id", "requestHeader": "name"} {
		if err := m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, arg) }); err != nil {
			return err
		}
	}
	return errors.Join(
		m.Rename("requestHeader", "request-header"),
		m.Edit("todos", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "pagination.limit", Offset: "pagination.offset"})
		}),
		m.Edit("deleteTodo", func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{}; return nil }),
	)
}
