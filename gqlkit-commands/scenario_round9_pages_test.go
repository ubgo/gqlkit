package commands

import (
	"errors"
	"slices"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9PagesScenarios are pages: which argument a paging style fills, what
// of the pages prints, and the columns a table makes itself. It joins
// tester A's k51, k53, k65 and k66 and her hint schemas with B's t2, t3, t5,
// t6 and p21.
func round9PagesScenarios() []*scenario {
	return []*scenario{{
		name: "round9-pages", app: "pages",
		cfg:        round7Config(1, map[string]string{"JSON": commandspec.ArgJSON, "DateTime": commandspec.ArgTime}),
		opts:       []commandgen.Option{commandgen.Hook(round9PagesHook)},
		setup:      round9PagesSetup,
		resolve:    round9PagesResolve(),
		outSecrets: map[string]string{"stream": round9Stream},
		token:      "tok-sentinel-r9p",
		probes:     round9PagesProbes(),
		steps:      slices.Concat(round9PagesArguments(), round9PagesRaw(), round9PagesTables(), round9PagesRuns()),
	}}
}

func round9PagesHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "pages", Summary: "Pages and tables"}
	m.Secrets.Fields = []string{"Key.id", "Crate.codes"}
	errs := round7Renames(m, map[string]string{"events": "event list", "users": "user list", "orders": "order list", "crates": "crate list", "feed": "feed", "notes": "note list", "items": "item list", "media": "medium list", "widgets": "widget list", "widget": "widget get", "createWidget": "widget create", "createCrate": "crate create"})
	for field, style := range map[string]string{"events": commandspec.PagingRelay, "users": commandspec.PagingOffset, "orders": commandspec.PagingCursor, "feed": commandspec.PagingRelay} {
		// A size of 3 lets a few rows be several pages.
		errs = append(errs, m.Page(m.Field(field), commandspec.PagingSpec{Style: style, Max: 3}))
	}
	errs = append(errs, m.Page(m.Field("crates"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: ".totalPages", Items: ".rows", Max: 3}))
	m.Field("media").Output = &commandspec.CommandOutput{From: ".media"}
	m.Field("createWidget").Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{
		"tenth": {Kind: commandspec.FormatTemplate, Text: "{{index .s 99}}"},
		"env":   {Kind: commandspec.FormatKeyValue, Key: "s", Value: "n"},
	}}
	round8Adds(m, "raw", "Print a list's bytes", commandspec.CustomSpec{Positional: []string{"list"}})
	return errors.Join(errs...)
}

func round9PagesSetup(a *App, _ *scenRun) {
	a.Handle("raw", func(c *Ctx) error {
		res, err := c.CallAll(c.Args[0], nil)
		if err != nil {
			return err
		}
		return c.Print(res.Raw)
	})
}

// round9PagesResolve is a server of seven users, that gives at most five a
// time and three unless asked.
func round9PagesResolve() func(c *scenCall) any {
	fake := round7Fake("round9-pages", nil)
	users := round9Rows(7, func(i int) any {
		n := strconv.Itoa(i)
		return obj{"id": "u" + n, "name": "User " + n, "key": obj{"id": round9Stream}}
	})
	page := func(args map[string]any, size string, start int) ([]any, string, bool) {
		n := argInt(args, size, 3)
		rows := window(users, start, min(n, 5))
		end := start + len(rows)
		return rows, strconv.Itoa(end), end < len(users)
	}
	from := func(args map[string]any) int {
		n, _ := strconv.Atoi(argStr(args, "after"))
		return n
	}
	connection := func(args map[string]any) any {
		rows, end, more := page(args, "first", from(args))
		var edges []any
		for _, r := range rows {
			edges = append(edges, obj{"node": r})
		}
		return obj{"edges": edges, "pageInfo": obj{"hasNextPage": more, "endCursor": end}}
	}
	return func(c *scenCall) any {
		switch c.Field {
		case "events":
			return connection(c.Args)
		case "feed":
			in, _ := c.Args["page"].(map[string]any)
			return connection(in)
		case "users":
			rows, _, _ := page(c.Args, "limit", argInt(c.Args, "offset", 0))
			return rows
		case "orders":
			rows, end, more := page(c.Args, "limit", from(c.Args))
			if !more {
				return obj{"items": rows, "nextCursor": nil}
			}
			return obj{"items": rows, "nextCursor": end}
		case "crates":
			size := min(argInt(c.Args, "pageSize", 3), 5)
			rows, _, _ := page(c.Args, "pageSize", (argInt(c.Args, "pageNo", 1)-1)*size)
			return obj{"rows": rows, "totalPages": (len(users) + size - 1) / size}
		case "createCrate":
			return obj{"id": "c1", "codes": []any{round9Stream, round9Stream}}
		}
		return fake(c)
	}
}

func round9PagesProbes() []scenProbe {
	hints := func(res *commandgen.Result, err error) string {
		if err != nil {
			return "error: " + err.Error()
		}
		return res.Summary.Text()
	}
	return []scenProbe{
		{note: "K6: a page whose totals are in an object", report: hints, builds: true, reports: []string{`From: ".results"`}},
		{note: "K59: of two fields as deep neither is taken", fails: "from.after or to.after", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			return m.Page(m.Field("notes"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
		})}},
	}
}
