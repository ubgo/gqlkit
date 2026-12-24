// Command gen writes the shop's commands (package cmdlist) from
// schema.graphql. Run it from examples/commands/paging with `go run ./gen`
// (task examples:commands:paging:generate) after changing this file or the
// schema; it prints the summary, so a list left unpaged shows at once.
//
// Each hook below is one step of the paging guide
// (docs/commands/paging.md): nothing is paged unless a hook pages it.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ds:def id=paging-gen-main-kcu876du span=+30
func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// config is the shop's generator config; root is the example folder.
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "schema.graphql")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		// "product list", "report list": the noun is the group.
		Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
	}
}

// options are the shop's hooks.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Hook(app),
		commandgen.Hook(pageRelay),
		commandgen.Hook(pageCursors),
		commandgen.Hook(pageOffsets),
		commandgen.Hook(pageNumbers),
	}
}

// app names the app, sets the page size --all asks for and the most items
// one run collects (the stop of --all), and names the lists GroupVerb
// calls "get" (their answer is a page object, not a list).
// ds:def id=paging-app-jg6ndhha
func app(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "shop", Summary: "Products, orders and reports of the widgets shop"}
	m.Paging.PageSize = 500
	m.Paging.MaxItems = 1000
	return errors.Join(
		m.Rename("reports", "report list"), m.Rename("logs", "log list"),
		m.Rename("events", "event list"), m.Rename("reviews", "review list"),
	)
}

// pageRelay pages two connections. products takes 250 a page at most.
// featuredProducts, a connection that is never long, stays unpaged.
// ds:def id=paging-relay-qmt853xf
func pageRelay(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("products"), commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes", Max: 250,
		}),
		m.Page(m.Field("collections"), commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes",
		}),
	)
}

// pageCursors pages the APIs that answer the next cursor, whatever they call
// it. The fake server repeats a cursor of activity.
// ds:def id=paging-names-8t7365ns
func pageCursors(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("customers"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "customers",
		}),
		m.Page(m.Field("events"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken", Next: "nextToken", Items: "items",
		}),
		m.Page(m.Field("reviews"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "pageSize", Cursor: "pageToken", Next: "nextPageToken", Items: "reviews",
		}),
		m.Page(m.Field("activity"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "items", Max: 10,
		}),
	)
}

// pageOffsets pages the APIs that take an offset. Their answer is the list
// itself, so there are no Items to name. The fake server fails one record of
// the second page of invoices.
// ds:def id=paging-offset-nes99xmm
func pageOffsets(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("orders"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("invoices"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Max: 10}),
	)
}

// pageNumbers pages the APIs that number their pages: reports from 1 (the
// default), logs from 0.
// ds:def id=paging-number-23w6ue98
func pageNumbers(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("reports"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: "totalPages", Items: "rows",
		}),
		m.Page(m.Field("logs"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: "hasMore", Items: "entries", Start: commandspec.Ptr(0),
		}),
	)
}
