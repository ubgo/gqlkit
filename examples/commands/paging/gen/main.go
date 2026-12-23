// Command gen writes the shop's command list (package cmdlist) from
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

// options are the shop's hooks, one per step of the guide, in order.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Hook(app),
		commandgen.Hook(pageRelay),
		commandgen.Hook(pageByStyle),
		commandgen.Hook(pageByNumber),
		commandgen.Hook(pageOwnNames),
		commandgen.Hook(pageFaulty),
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

// pageRelay pages every query whose answer has the whole Relay shape, caps
// products at the 250 a page the server allows, and turns paging off again
// for featured products, a connection that never holds more than three.
// ds:def id=paging-relay-qmt853xf
func pageRelay(m *commandgen.Model) error {
	for _, c := range m.Commands {
		if op := m.Operation(c); op != nil && op.Paging == commandspec.PagingRelay {
			if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay}); err != nil {
				return err
			}
		}
	}
	return errors.Join(
		m.Page(m.Field("products"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 250}),
		// A zero PagingSpec turns paging off: one request, as the server answers.
		m.Page(m.Field("featuredProducts"), commandspec.PagingSpec{}),
	)
}

// pageByStyle pages cursor and offset APIs by the style alone: the parts
// are found by the style's default names (limit, after, nextCursor;
// limit, offset).
// ds:def id=paging-style-nes99xmm
func pageByStyle(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("customers"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("orders"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
	)
}

// pageByNumber pages two page-number APIs. The page style is never
// recognised from the schema, so every part is named: the page argument,
// the size argument, where the answer says the pages end, and the items.
// Reports count pages from 1 (the default), logs from 0.
// ds:def id=paging-number-23w6ue98
func pageByNumber(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("reports"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize",
			TotalPages: ".totalPages", Items: ".rows",
		}),
		m.Page(m.Field("logs"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "page", Limit: "perPage",
			HasNext: ".hasMore", Items: ".entries", Start: commandspec.Ptr(0),
		}),
	)
}

// pageOwnNames pages two APIs whose names no style knows. Events name
// every part in the spec; for reviews the hook teaches the cursor style
// the API's names first, so the style alone finds them.
// ds:def id=paging-names-8t7365ns
func pageOwnNames(m *commandgen.Model) error {
	m.Paging.Cursor.Limit = append(m.Paging.Cursor.Limit, "pageSize")
	m.Paging.Cursor.Cursor = append(m.Paging.Cursor.Cursor, "pageToken")
	m.Paging.Cursor.Next = append(m.Paging.Cursor.Next, "nextPageToken")
	return errors.Join(
		m.Page(m.Field("events"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken",
			Next: ".nextToken", Items: ".items",
		}),
		m.Page(m.Field("reviews"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
	)
}

// pageFaulty pages the two queries the fake server answers badly, for the
// safety section: activity repeats a cursor, invoices fail one record on
// page 2. Max keeps their pages at 10, so a run reads several.
// ds:def id=paging-faulty-w782wwug
func pageFaulty(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("activity"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Max: 10}),
		m.Page(m.Field("invoices"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Max: 10}),
	)
}
