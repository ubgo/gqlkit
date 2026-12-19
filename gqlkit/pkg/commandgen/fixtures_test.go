package commandgen

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The golden fixtures, each a schema plus the Config and options a
// project's gen/main.go would pass. Every setting is a hook: nothing is
// paged, confirmed or secret unless the fixture says so.

// fixture is one golden case.
type fixture struct {
	name    string
	schema  string
	scalars map[string]string
	opts    []Option
}

// edit runs f on the command of a root field, failing when there is none.
func edit(m *Model, field string, f func(c *commandspec.Command) error) error {
	c := m.Field(field)
	if c == nil {
		return fmt.Errorf("no command for %s", field)
	}
	return f(c)
}

// rename names the command of a root field.
func rename(m *Model, field, name string) error {
	return edit(m, field, func(c *commandspec.Command) error { c.Name = name; return nil })
}

// page pages the command of a root field.
func page(m *Model, field string, p commandspec.PagingOverride) error {
	return edit(m, field, func(c *commandspec.Command) error { return m.Page(c, p) })
}

// positional makes arguments of a root field's command positional.
func positional(m *Model, field string, names ...string) error {
	return edit(m, field, func(c *commandspec.Command) error { return m.Positional(c, names...) })
}

// confirm asks before a root field's command runs.
func confirm(m *Model, field, message string) error {
	return edit(m, field, func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{Message: message}; return nil })
}

// steps runs hook steps in order, stopping at the first error.
func steps(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// app names the app.
func app(m *Model, name, summary string) {
	m.App = commandspec.App{Name: name, Summary: summary}
}

var fixtures = []fixture{
	{
		// acme-shop: Relay paging, an enum list, an input object, a
		// confirmation, a secret argument and field, and an app format.
		name: "acme-shop", schema: "testdata/acme-shop/schema.graphql",
		opts: []Option{Hook(func(m *Model) error {
			app(m, "acme-shop", "Orders and products of an Acme shop")
			m.Output.Formats = map[string]*commandspec.Format{"emails": {Kind: commandspec.FormatLines, Path: ".customer.email"}}
			m.Secrets.Fields = []string{"ApiKey.secret"}
			m.Errors.Exact = map[string]int{"ORDER_ALREADY_SHIPPED": 6}
			return steps(
				page(m, "customers", commandspec.PagingOverride{Style: commandspec.PagingCursor}),
				page(m, "products", commandspec.PagingOverride{Style: commandspec.PagingOffset}),
				rename(m, "orders", "order list"),
				page(m, "orders", commandspec.PagingOverride{Style: commandspec.PagingRelay}),
				edit(m, "orders", func(c *commandspec.Command) error {
					c.Output.Columns = columns("number", "status", "total", "CUSTOMER=.customer.email", "createdAt")
					return nil
				}),
				rename(m, "cancelOrder", "order cancel"),
				positional(m, "cancelOrder", "id"),
				confirm(m, "cancelOrder", "Cancel order {id}?"),
				positional(m, "order", "id"),
				positional(m, "deleteProduct", "id"),
				confirm(m, "deleteProduct", ""),
				rename(m, "revealApiKey", "api-key reveal"),
				positional(m, "revealApiKey", "id"),
				rename(m, "createApiKey", "api-key create"),
				edit(m, "createApiKey", func(c *commandspec.Command) error {
					a := c.Arg("seed")
					a.Secret, a.Doc = true, "Extra entropy for the key, read from stdin"
					return nil
				}),
			)
		})},
	},
	{
		name: "notes", schema: "testdata/notes/schema.graphql",
		opts: []Option{Hook(func(m *Model) error {
			app(m, "notes", "")
			return steps(positional(m, "deleteNote", "id"), confirm(m, "deleteNote", ""), positional(m, "note", "id"))
		})},
	},
	{
		// The mockapi test server as a command line (example-commands
		// uses the same).
		name: "mockapi", schema: "../../../mockapi/graph/schema.graphqls",
		scalars: map[string]string{"DateTime": commandspec.ArgTime, "Metadata": commandspec.ArgJSON, "Cursor": commandspec.ArgString},
		opts: []Option{
			Filter(func(op *Operation) bool { return op.Name != "node" }),
			Hook(func(m *Model) error {
				app(m, "acme", "Todos and users of the mock API")
				m.Errors.Exact = map[string]int{"MOCK_FAILURE": 1}
				m.Errors.Segment = map[string]int{"NOT_FOUND": 5}
				for field, name := range map[string]string{"todosConnection": "todo page", "search": "search", "echo": "echo", "sum": "sum", "ping": "ping", "serverInfo": "server-info", "fail": "fail", "requestHeader": "request-header", "upsertUser": "user upsert", "completeAllTodos": "todo complete-all"} {
					if err := rename(m, field, name); err != nil {
						return err
					}
				}
				return steps(
					positional(m, "todo", "id"),
					page(m, "todos", commandspec.PagingOverride{Style: commandspec.PagingOffset}),
					edit(m, "todosConnection", func(c *commandspec.Command) error {
						c.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: columns("id", "text", "done", "priority", "createdAt", "metadata")}
						return nil
					}),
					positional(m, "user", "id"),
					positional(m, "search", "term"),
					positional(m, "echo", "message"),
					positional(m, "sum", "a", "b"),
					positional(m, "requestHeader", "name"),
					positional(m, "updateTodo", "id"),
					positional(m, "deleteTodo", "id"),
					confirm(m, "deleteTodo", ""),
					confirm(m, "completeAllTodos", "Mark every todo done?"),
				)
			}),
		},
	},
	{
		// shapes: every GraphQL shape with the generator's defaults, so the
		// golden files show what each shape becomes. Only what the defaults
		// cannot name is set.
		name: "shapes", schema: "testdata/shapes/schema.graphql",
		scalars: map[string]string{"Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON, "Cursor": commandspec.ArgString},
		opts:    []Option{Hook(shapesHook)},
	},
	{
		// catalog with its paging stated.
		name: "catalog", schema: "testdata/catalog/schema.graphql",
		opts: []Option{Hook(catalogHook)},
	},
	{
		// catalog with nothing set: nothing is paged, confirmed or secret;
		// the summary's hints name what could be.
		name: "catalog-bare", schema: "testdata/catalog/schema.graphql",
		opts: []Option{Hook(func(m *Model) error { app(m, "catalog", ""); return nil })},
	},
}

// shapesHook is the shapes fixture's hook (also used by the shape tests).
func shapesHook(m *Model) error {
	app(m, "shapes", "Widgets and gadgets of a synthetic API")
	m.Secrets.Fields = []string{"Owner.token"}
	for field, name := range map[string]string{"named": "named list", "node": "node get", "widgetCount": "widget count", "serverTime": "server-time", "settings": "settings", "viewer": "viewer", "clash": "widget clash", "setOwnerToken": "owner set-token", "archiveAllWidgets": "widget archive-all", "ping": "ping", "widgetsByOffset": "widget page", "gadgetPage": "gadget pages"} {
		if err := rename(m, field, name); err != nil {
			return err
		}
	}
	return steps(
		positional(m, "things", "term"),
		positional(m, "node", "id"),
		edit(m, "setOwnerToken", func(c *commandspec.Command) error { c.Arg("token").Flag = "new-token"; return nil }),
		page(m, "gadgetPage", commandspec.PagingOverride{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".nextCursor", Items: ".items"}),
	)
}

// catalogHook states the catalog's paging.
func catalogHook(m *Model) error {
	app(m, "catalog", "A synthetic shop with every paging shape")
	m.Paging.PageSize, m.Paging.MaxItems = 500, 2000
	return steps(
		// A Relay API like many e-commerce platforms: the parts are found
		// by the relay names; the server takes at most 250 a page.
		page(m, "products", commandspec.PagingOverride{Style: commandspec.PagingRelay, Max: 250}),
		page(m, "customers", commandspec.PagingOverride{Style: commandspec.PagingCursor}),
		page(m, "orders", commandspec.PagingOverride{Style: commandspec.PagingOffset}),
		// Odd names, stated in full.
		rename(m, "reports", "report list"),
		page(m, "reports", commandspec.PagingOverride{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: ".totalPages", Items: ".rows"}),
		rename(m, "logs", "log list"),
		page(m, "logs", commandspec.PagingOverride{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".hasMore", Items: ".entries"}),
		rename(m, "events", "event list"),
		page(m, "events", commandspec.PagingOverride{Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken", Next: ".nextToken", Items: ".items"}),
		rename(m, "searchProducts", "product search"),
		rename(m, "rateLimit", "quota get"),
		rename(m, "exportProducts", "product export"),
		rename(m, "renderDocument", "document render"),
		positional(m, "deleteProduct", "id"),
		confirm(m, "deleteProduct", ""),
		rename(m, "approveRefund", "refund approve"),
		positional(m, "approveRefund", "id"),
		confirm(m, "approveRefund", "Approve refund {id}?"),
	)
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
