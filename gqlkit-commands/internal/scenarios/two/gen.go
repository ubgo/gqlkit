// Package two is blind test 5's app whose arguments are named like the
// runner's flags, with nested page paths, a switch that sends a text and a
// key-value default format; and whole, one input object two levels deep.
package two

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are two, and the tiny app whole.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "BigInt": commandspec.ArgInt}},
		Opts:   []commandgen.Option{commandgen.Hook(hook)},
	}, {
		Dir:    "cmdlist_whole",
		Config: commandgen.Config{Schema: []string{"whole.graphql"}},
		Opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.App = commandspec.App{Name: "whole", Summary: "One input object"}
			return nil
		})},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "two", Summary: "Two"}
	m.Paging.PageSize, m.Paging.MaxItems = 3, 7
	cursor := func(limit, arg, next, items string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: limit, Cursor: arg, Next: next, Items: items}
	}
	nested := cursor("size", "token", "page.next", "data.items")
	nested.Max = 2
	const from = "data.items"
	pair := func(style string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Style: style, Key: "name", Value: "big"}
	}
	return errors.Join(
		m.Page(m.Field("clashList"), cursor("first", "after", "page.next", "data.items")),
		m.Page(m.Field("nested"), nested),
		m.Page(m.Field("intCursor"), cursor("limit", "after", "next", "ints")),
		m.Page(m.Field("pageOnly"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", TotalPages: "page.last", Items: "data.items"}),
		m.Page(m.Field("curBefore"), cursor("limit", "before", "page.next", "data.items")),
		m.Edit("t", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("search", func(c *commandspec.Command) error { return m.Positional(c, "term", "ids...") }),
		m.Edit("bulk", func(c *commandspec.Command) error { return m.Positional(c, "name", "ids...") }),
		hooks.Edit(m, "ts", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "big", "f", "PARTS=.parts", "at")}
		}),
		hooks.Define(m, "nums", hooks.Template("{{range .}}{{.id}} big={{.big}} n={{.n}} f={{.f}} {{if gt .n 1}}gt{{end}}\n{{end}}"), "ts"),
		hooks.Define(m, "one", hooks.Template("{{.id}}:{{.big}}:{{.f}}:{{.name}}\n"), "clash"),
		hooks.Define(m, "parts", hooks.Template("{{range .}}{{range .parts}}{{.sku}}\n{{end}}{{end}}"), "ts"),
		hooks.Define(m, "kvb", hooks.Pairs("", "id", "big"), "ts"),
		hooks.Edit(m, "wrap2", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: from, Define: map[string]*commandspec.Format{
				"kf": pair(""), "kj": pair(commandspec.KVJSON), "kp": pair(""),
			}}
		}),
		hooks.Edit(m, "kvs", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: from, Columns: commandspec.Columns("id", "name"), Default: "kv", FormatFlag: "format", FormatShort: "f",
				Define: map[string]*commandspec.Format{"kv": pair("")}, Formats: []string{"kv", "json", "table"}}
		}),
		hooks.Edit(m, "mapped", func(c *commandspec.Command) {
			c.Arg("replace").Bool = &commandspec.BoolMap{Flag: "replace", True: "yes!", False: "no!"}
			c.Arg("apply").Invert = &commandspec.Invert{Flag: "preview"}
			c.Arg("mode").Choices = []string{"Alpha", "beta"}
		}),
	)
}
