// Package probe is blind test 5's app of every input kind, ten paged commands
// and every answer shape.
package probe

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the app with one level of fields as flags, with two, with none,
// and with every list split at commas.
func Lists() []harness.List {
	list := func(dir string, in commandgen.InputObjects, more func(m *commandgen.Model) error) harness.List {
		return harness.List{
			Dir: dir,
			Config: commandgen.Config{Scalars: map[string]string{
				"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "BigInt": commandspec.ArgInt, "JSON": commandspec.ArgJSON, "Decimal": commandspec.ArgFloat,
			}, InputObjects: in},
			Opts: []commandgen.Option{commandgen.Hook(hook), commandgen.Hook(more)},
		}
	}
	return []harness.List{
		list("", commandgen.InputObjects{}, own),
		list("cmdlist_flat2", commandgen.InputObjects{Flatten: commandspec.Ptr(2), Prefix: true}, func(*commandgen.Model) error { return nil }),
		list("cmdlist_flat0", commandgen.InputObjects{Flatten: commandspec.Ptr(0)}, func(*commandgen.Model) error { return nil }),
		list("cmdlist_comma", commandgen.InputObjects{}, func(m *commandgen.Model) error { m.Flags.Lists.Comma = commandspec.CommaAll; return nil }),
	}
}

// own adds what the app wrote in Go.
func own(m *commandgen.Model) error {
	hooks.Add(m, "echo-print", "Print what is given", commandspec.CustomSpec{Positional: []string{"[JSON]"}, Flags: map[string]*commandspec.CustomFlag{
		"str": {Type: commandspec.CustomFlagString, Doc: "s"}, "num": {Type: commandspec.CustomFlagInt, Doc: "n"}, "strs": {Type: commandspec.CustomFlagList, Doc: "ss"},
		"dur": {Type: commandspec.CustomFlagDuration, Doc: "d"}, "bo": {Type: commandspec.CustomFlagBool, Doc: "b"},
	}}).Output = &commandspec.CommandOutput{}
	hooks.Add(m, "typed", "Send a value of a Go type", commandspec.CustomSpec{Positional: []string{"CASE"}})
	return hooks.Define(m, "gofmt", commandspec.Format{Kind: commandspec.FormatGo, Code: "OffDump"}, "off")
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "probe", Summary: "Probe"}
	m.Paging.MaxItems = 50
	m.Paging.PageSize = 10
	var errs []error
	for field, args := range map[string][]string{
		"posStr": {"s"}, "posInt": {"i"}, "posFloat": {"f"}, "posEnum": {"e"}, "posTime": {"t"}, "posDate": {"d"}, "posBig": {"b"},
		"posId": {"ident"}, "posList": {"first", "rest..."}, "posInts": {"rest..."}, "posEnums": {"rest..."}, "posOpt": {"a", "b"},
		"item": {"id"}, "del": {"id"},
	} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }))
	}
	return errors.Join(append(errs, paging(m), others(m))...)
}

func paging(m *commandgen.Model) error {
	var errs []error
	numbered := func(p commandspec.PagingSpec) commandspec.PagingSpec {
		p.Style, p.Page, p.Limit, p.Items = commandspec.PagingPage, "page", "perPage", "rows"
		return p
	}
	for field, p := range map[string]commandspec.PagingSpec{
		"relay":      {Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes"},
		"relayEdges": {Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node", Max: 20},
		"cur":        {Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "items"},
		"off":        {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"},
		"offObj":     {Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows", Total: "total"},
		"num":        numbered(commandspec.PagingSpec{TotalPages: "totalPages"}),
		"numMore":    numbered(commandspec.PagingSpec{HasNext: "meta.hasMore", Start: commandspec.Ptr(0)}),
		"numShort":   numbered(commandspec.PagingSpec{}),
		"numStr":     numbered(commandspec.PagingSpec{TotalPages: "totalPages"}),
	} {
		errs = append(errs, m.Page(m.Field(field), p))
	}
	// With Flatten 0 offIn's page.limit argument does not exist.
	if c := m.Field("offIn"); c.Arg("page.limit") != nil {
		errs = append(errs, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "page.limit", Offset: "page.offset", Items: ""}))
	}
	return errors.Join(errs...)
}

func others(m *commandgen.Model) error {
	errs := []error{
		hooks.Edit(m, "hdef", func(c *commandspec.Command) {
			for arg, def := range map[string]any{
				"s": "hook", "i": 42, "b": true, "ss": []any{"p", "q"}, "t": "2026-02-02T00:00:00Z", "e": "BLUE", "f": 2.5, "j": map[string]any{"k": 1},
			} {
				c.Arg(arg).Default = def
			}
		}),
		hooks.Edit(m, "textFile", func(c *commandspec.Command) { c.Arg("body").File = true }),
		hooks.Edit(m, "login", func(c *commandspec.Command) {
			c.Arg("pin").Secret = true
			if a := c.Arg("input.phrase"); a != nil {
				a.Secret = true
			} else {
				c.Whole("input").SecretFields = []string{"phrase"}
			}
		}),
		hooks.Edit(m, "del", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Delete {id}?"} }),
	}
	for name, style := range map[string]string{"kv": "", "kvsh": commandspec.KVShell, "kvj": commandspec.KVJSON, "kvy": commandspec.KVYAML, "kvp": commandspec.KVPlain} {
		errs = append(errs, hooks.Define(m, name, hooks.Pairs(style, "id", "name"), "items"))
	}
	return errors.Join(append(errs,
		hooks.Define(m, "ids", *hooks.IDs(), "items", "relay"),
		hooks.Define(m, "tpl", hooks.Template("{{range .}}{{.id}}={{.name}}\n{{end}}"), "off"),
	)...)
}
