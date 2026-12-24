package commandgen

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// setting is what the guard below knows of one exported field: wrong are
// settings of it that can never work (a name nothing has, a value of the
// wrong kind), each refused at generation; why is the reason a wrong one
// cannot be known there, for a field with none.
type setting struct {
	wrong []wrong
	why   string
}

// wrong is one setting that can never work and what its refusal says, or
// the summary's note where Go code of the app could still help.
type wrong struct {
	set  func(cfg *Config, m *Model)
	want string
}

const (
	freeText  = "free text for people; it names nothing"
	anyBool   = "a switch; both values work"
	computed  = "the generator computes it and overwrites what a hook sets"
	converted = "a part paging looks for; a schema with none of them is told by Model.Page"
)

func because(why string) setting { return setting{why: why} }

// onModel is a wrong setting a hook makes.
func onModel(want string, f func(m *Model)) wrong {
	return wrong{func(_ *Config, m *Model) {
		if m != nil {
			f(m)
		}
	}, want}
}

// onConfig is a wrong setting of Config.
func onConfig(want string, f func(cfg *Config)) wrong {
	return wrong{func(cfg *Config, m *Model) {
		if m == nil {
			f(cfg)
		}
	}, want}
}

// onCommand and onArg are wrong settings of the command of a field and of
// one of its arguments.
func onCommand(field, want string, f func(c *commandspec.Command)) wrong {
	return onModel(want, func(m *Model) { f(m.Field(field)) })
}

func onArg(field, arg, want string, f func(a *commandspec.Arg)) wrong {
	return onCommand(field, want, func(c *commandspec.Command) { f(c.Arg(arg)) })
}

func refused(w ...wrong) setting { return setting{wrong: w} }

// lookup is a list's lookup of set(id), changed by f.
func lookup(want string, f func(r *commandspec.Resolve)) wrong {
	return onModel(want, func(m *Model) {
		r := &commandspec.Resolve{Uses: []string{"slug"}, Query: `query($slug: String!) { org(slug: $slug) { id } }`, Pick: ".org.id"}
		f(r)
		m.Values = map[string]*commandspec.Value{"slug": {Default: commandspec.Ptr("s")}}
		m.Arguments = map[string]*commandspec.ListBinding{"set.id": {Resolve: r}}
		c := m.Field("set")
		c.Values = append(c.Values, "slug")
		c.Arg("id").Source = &commandspec.ArgSource{Resolve: "set.id"}
	})
}

// fallback is a value's lookup, changed by f.
func fallback(want string, f func(v *commandspec.Fallback)) wrong {
	return onModel(want, func(m *Model) {
		fb := &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}
		f(fb)
		m.Values = map[string]*commandspec.Value{"me": {Fallback: fb}}
	})
}

// formatOf is a format of one command, and of the list.
func formatOf(want string, f commandspec.Format) wrong {
	return onCommand("ws", want, func(c *commandspec.Command) {
		c.Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"mine": &f}}
	})
}

// pagedBy is the paging of ws, changed by f.
func pagedBy(want string, f func(p *commandspec.PagingSpec)) wrong {
	return onCommand("ws", want, func(c *commandspec.Command) {
		c.Document = `query($limit: Int, $offset: Int, $cursor: String, $page: Int, $tag: String) { ws(limit: $limit, offset: $offset, cursor: $cursor, page: $page, tag: $tag) { items { id } names next more total nextObj { id } } }`
		c.SelectPlaceholder = `items { id } names next more total nextObj { id }`
		p := &commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"}
		f(p)
		c.Paging = p
	})
}

// confirms is a confirmation of drop.
func confirms(want string, how commandspec.Confirm) wrong {
	return onCommand("drop", want, func(c *commandspec.Command) { c.Confirm = &how })
}

func hookRef(want string, r commandspec.HookRef) wrong {
	return onModel(want, func(m *Model) { m.Hooks.Before = append(m.Hooks.Before, r) })
}

func exits(name, want string, f func(e *commandspec.Errors, m map[string]int)) wrong {
	return onModel("Errors."+name+want, func(m *Model) { f(&m.Errors, map[string]int{"NOPE": 77}) })
}

// Blind test 6 (H1, H4, H11, H13 to H21, H26, H27, H29): a setting that
// names something nothing has, or that does not fit what it is set on,
// passed generation and a user met it at a run. Every exported setting of
// Config, the list, a command and an argument, and of what they hold, is
// here with wrong settings generation refuses, or with the reason one
// cannot be known there. A setting added later fails until it is decided.
func TestEverySettingIsCheckedOrExplained(t *testing.T) {
	t.Parallel()
	settings := map[string]setting{
		"Config.Schema":  refused(onConfig("nope.graphql", func(c *Config) { c.Schema = []string{"nope.graphql"} })),
		"Config.Output":  refused(onConfig(`Config.Package "a-b"`, func(c *Config) { c.Package, c.Output = "", "a-b" })),
		"Config.Package": refused(onConfig(`Config.Package "func"`, func(c *Config) { c.Package = "func" }), onModel(`Model.Package "a-b"`, func(m *Model) { m.Package = "a-b" })),
		"Config.Scalars": refused(
			onConfig(`Config.Scalars["Nope"]`, func(c *Config) { c.Scalars = map[string]string{"Nope": commandspec.ArgTime} }),
			onConfig(`Config.Scalars["W"]`, func(c *Config) { c.Scalars = map[string]string{"W": commandspec.ArgTime} }),
			onConfig(`"nope" is not one of`, func(c *Config) { c.Scalars = map[string]string{"Any": "nope"} })),
		"Naming.Command":       because("a function of the app; the names it gives are checked as Command.Name"),
		"Naming.Flag":          because("a function of the app; the names it gives are checked as Arg.Flag"),
		"InputObjects.Flatten": refused(onConfig("InputObjects.Flatten", func(c *Config) { c.InputObjects.Flatten = commandspec.Ptr(-1) })),
		"InputObjects.Prefix":  because(anyBool),
		"InputObjects.WholeFlag": refused(onConfig("InputObjects.WholeFlag", func(c *Config) {
			c.InputObjects.WholeFlag = "--x"
		})),
		"Config.ClashPrefix":     refused(onConfig("ClashPrefix", func(c *Config) { c.ClashPrefix = "--x" })),
		"FlagSetting.Name":       refused(onConfig("is not a flag name", func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{commandspec.FlagJQ: {Name: "--q"}} })),
		"FlagSetting.Short":      refused(onConfig("must be one ASCII letter", func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{commandspec.FlagJQ: {Short: "qq"}} })),
		"FlagSetting.Off":        refused(onConfig("is not a translation flag", func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{"nope": {Off: true}} })),
		"FlagSetting.Everywhere": refused(onConfig("can be on every command", func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{commandspec.FlagJQ: {Everywhere: true}} })),

		"App.Name":            refused(onModel("App.Name", func(m *Model) { m.App.Name = "A b" })),
		"App.Summary":         because(freeText),
		"List.GroupSummaries": refused(onModel(`GroupSummaries["nope"]`, func(m *Model) { m.GroupSummaries = map[string]string{"nope": "x"} })),
		"List.Groups": refused(
			onModel(`Groups["nope"]`, func(m *Model) { m.Groups = map[string][]string{"nope": {"n"}} }),
			onModel(`Groups["w"]`, func(m *Model) { m.Groups = map[string][]string{"w": {"n n"}} })),
		"List.ListVerb": refused(onModel("ListVerb", func(m *Model) { m.ListVerb = "nope" })),

		"Value.Flag": refused(onModel("flag name", func(m *Model) {
			m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr("--v")}}
			m.Field("ws").Arg("limit").Source = &commandspec.ArgSource{Value: "v"}
		})),
		"Value.Short": refused(onModel(`Values["v"].Short`, func(m *Model) { m.Values = map[string]*commandspec.Value{"v": {Short: "vv"}} })),
		"Value.Default": refused(onModel("Default", func(m *Model) {
			m.Values = map[string]*commandspec.Value{"v": {Default: commandspec.Ptr("ten")}}
			c := m.Field("ws")
			c.Values = append(c.Values, "v")
			c.Arg("limit").Source = &commandspec.ArgSource{Value: "v"}
		})),
		"Value.Doc":      because(freeText),
		"Fallback.Query": refused(fallback("nope", func(f *commandspec.Fallback) { f.Query = "{ nope { id } }" }), fallback("needs Query", func(f *commandspec.Fallback) { f.Query = "" })),
		"Fallback.Pick":  refused(fallback(".me.nope", func(f *commandspec.Fallback) { f.Pick = ".me.nope" }), fallback(".me", func(f *commandspec.Fallback) { f.Pick = ".me" })),

		"Resolve.Uses":     refused(lookup("nope", func(r *commandspec.Resolve) { r.Uses = []string{"nope"} })),
		"Resolve.Query":    refused(lookup("nope", func(r *commandspec.Resolve) { r.Query = `{ nope { id } }` })),
		"Resolve.Pick":     refused(lookup(".org.nope", func(r *commandspec.Resolve) { r.Pick = ".org.nope" }), lookup(".org", func(r *commandspec.Resolve) { r.Pick = ".org" })),
		"Resolve.NotFound": refused(lookup("{nope}", func(r *commandspec.Resolve) { r.NotFound = "no {nope}" })),
		"Resolve.Cache":    refused(lookup("Cache", func(r *commandspec.Resolve) { r.Cache = "nope" })),

		"Lists.Comma":            refused(onModel("Flags.Lists.Comma", func(m *Model) { m.Flags.Lists.Comma = "nope" })),
		"Enums.CaseInsensitive":  because(anyBool),
		"TimeFlags.Relative":     because(anyBool),
		"Flags.FileRef":          because("the sign before a file's name; any text works, and \"\" turns it off"),
		"OutputDefault.TTY":      refused(onModel("Output.Default.TTY", func(m *Model) { m.Output.Default.TTY = "nope" })),
		"OutputDefault.Pipe":     refused(onModel("Output.Default.Pipe", func(m *Model) { m.Output.Default.Pipe = "nope" })),
		"Output.Pretty":          refused(onModel("Output.Pretty", func(m *Model) { m.Output.Pretty = "nope" })),
		"Output.Unwrap":          because(anyBool),
		"Output.ListStream":      because(anyBool),
		"Output.YAML":            because(anyBool),
		"TableConfig.MaxColumns": refused(onModel("MaxColumns", func(m *Model) { m.Output.Table.MaxColumns = -1 })),
		"TableConfig.Time":       refused(onModel("Output.Table.Time", func(m *Model) { m.Output.Table.Time = "nope" })),
		"Format.Kind":            refused(formatOf("Kind", commandspec.Format{Kind: "nope"})),
		"Format.From":            refused(formatOf(".nope", commandspec.Format{Kind: commandspec.FormatTable, From: ".nope", Columns: commandspec.Columns("id")})),
		"Format.Key":             refused(formatOf(".nope", commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".items", Key: ".nope", Value: ".id"})),
		"Format.Value":           refused(formatOf(".nope", commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".items", Key: ".id", Value: ".nope"})),
		"Format.Style":           refused(formatOf("Style", commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".items", Key: ".id", Value: ".name", Style: "nope"})),
		"Format.Path":            refused(formatOf(".nope", commandspec.Format{Kind: commandspec.FormatLines, Path: ".nope"})),
		"Format.Text":            refused(formatOf("nope", commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{.nope}}"})),
		"Format.Name":            because("the renderer the app registers with Mount; App.Check compares them"),
		"Column.Title":           because(freeText),
		"Column.Path": refused(formatOf(".nope", commandspec.Format{Kind: commandspec.FormatGo, Columns: commandspec.Columns("nope")}), onCommand("ws", "neither Path nor Func", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "X"}}, From: ".items"}
		}), onCommand("ws", ".nope", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("X=.nope"), From: ".items"}
		})),
		"Column.Func": refused(onCommand("ws", "cannot be written", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: ".items", Columns: []commandspec.Column{commandspec.ColumnFromFunc("X", func(map[string]any) string { return "" })}}
		})),
		"Column.Width": refused(onCommand("ws", "Width", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: ".items", Columns: []commandspec.Column{{Title: "ID", Path: ".id", Width: -1}}}
		})),

		"Secrets.Fields": refused(onModel("W.nope", func(m *Model) { m.Secrets.Fields = []string{"W.nope"} })),
		"Secrets.Mask":   because("the text shown for a secret; any text works"),
		"Secrets.When": refused(onModel("Secrets.When", func(m *Model) { m.Secrets.When = map[string]string{"W.nope": "on"} }), onModel("nope", func(m *Model) {
			m.Secrets.Fields, m.Secrets.When = []string{"W.name"}, map[string]string{"W.name": "nope"}
		}), onModel("mode", func(m *Model) {
			m.Secrets.Fields, m.Secrets.When = []string{"W.name"}, map[string]string{"W.name": "mode"}
		})),
		"Secrets.AlwaysMask": because(computed),
		"SecretField.Type":   because(computed),
		"SecretField.By":     because(computed),

		"Paging.PageSize":      refused(onModel("PageSize", func(m *Model) { m.Paging.PageSize = -1 })),
		"Paging.MaxItems":      refused(onModel("MaxItems", func(m *Model) { m.Paging.MaxItems = -1 })),
		"RelayPaging.First":    because(converted),
		"RelayPaging.After":    because(converted),
		"RelayPaging.PageInfo": because(converted),
		"RelayPaging.HasNext":  because(converted),
		"RelayPaging.End":      because(converted),
		"RelayPaging.Items":    because(converted),
		"CursorPaging.Limit":   because(converted),
		"CursorPaging.Cursor":  because(converted),
		"CursorPaging.Next":    because(converted),
		"CursorPaging.Items":   because(converted),
		"OffsetPaging.Limit":   because(converted),
		"OffsetPaging.Offset":  because(converted),
		"OffsetPaging.Items":   because(converted),
		"PagingSpec.Style":     refused(pagedBy("Style", func(p *commandspec.PagingSpec) { p.Style = "nope" })),
		"PagingSpec.Limit":     refused(pagedBy("nope", func(p *commandspec.PagingSpec) { p.Limit = "nope" }), pagedBy("tag", func(p *commandspec.PagingSpec) { p.Limit = "tag" })),
		"PagingSpec.Cursor":    refused(pagedBy("nope", func(p *commandspec.PagingSpec) { p.Cursor = "nope" }), pagedBy("limit", func(p *commandspec.PagingSpec) { p.Cursor = "limit" })),
		"PagingSpec.Offset": refused(pagedBy("nope", func(p *commandspec.PagingSpec) {
			*p = commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "nope", Items: ".items"}
		}), pagedBy("tag", func(p *commandspec.PagingSpec) {
			*p = commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "tag", Items: ".items"}
		})),
		"PagingSpec.Page": refused(pagedBy("nope", func(p *commandspec.PagingSpec) {
			*p = commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "limit", Page: "nope", Items: ".items"}
		})),
		"PagingSpec.Keep":    because(computed),
		"PagingSpec.Next":    refused(pagedBy(".nope", func(p *commandspec.PagingSpec) { p.Next = ".nope" }), pagedBy(".nextObj", func(p *commandspec.PagingSpec) { p.Next = ".nextObj" })),
		"PagingSpec.HasNext": refused(pagedBy(".nope", func(p *commandspec.PagingSpec) { p.HasNext = ".nope" })),
		"PagingSpec.TotalPages": refused(pagedBy(".nope", func(p *commandspec.PagingSpec) {
			*p = commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "limit", Page: "page", Items: ".items", TotalPages: ".nope"}
		})),
		"PagingSpec.Start": refused(pagedBy("Start", func(p *commandspec.PagingSpec) {
			*p = commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "limit", Page: "page", Items: ".items", Start: commandspec.Ptr(-1)}
		})),
		"PagingSpec.Items": refused(pagedBy(".nope", func(p *commandspec.PagingSpec) { p.Items = ".nope" }), pagedBy(".total", func(p *commandspec.PagingSpec) { p.Items = ".total" })),
		"PagingSpec.Max":   refused(pagedBy("Max", func(p *commandspec.PagingSpec) { p.Max = -1 })),

		"Errors.CodePath": refused(onModel(".message is text", func(m *Model) { m.Errors.CodePath = ".message.code" })),
		"Errors.Exact":    refused(exits("Exact", ".NOPE: exit 77", func(e *commandspec.Errors, m map[string]int) { e.Exact = m })),
		"Errors.Prefix":   refused(exits("Prefix", ".NOPE: exit 77", func(e *commandspec.Errors, m map[string]int) { e.Prefix = m })),
		"Errors.Segment":  refused(exits("Segment", ".NOPE: exit 77", func(e *commandspec.Errors, m map[string]int) { e.Segment = m })),
		"Errors.HTTP":     refused(exits("HTTP", ".NOPE", func(e *commandspec.Errors, m map[string]int) { e.HTTP = m })),
		"Errors.Exits":    refused(onModel("Errors.Exits", func(m *Model) { m.Errors.Exits = map[string]string{"3": "mine"} })),
		"Errors.Messages": refused(onModel("it is empty", func(m *Model) { m.Errors.Messages = map[string]string{"X": ""} })),

		"HookRef.Hook":     refused(hookRef("hook name is required", commandspec.HookRef{Commands: []string{"*"}})),
		"HookRef.Commands": refused(hookRef("nope", commandspec.HookRef{Hook: "h", Commands: []string{"nope *"}})),
		"Agents.Describe":  because(anyBool),
		"Agents.LlmsTxt":   refused(onModel("Agents.LlmsTxt", func(m *Model) { m.Agents.LlmsTxt = commandspec.Ptr("commands_gen.go") })),
		"Agents.RawAPI":    because(anyBool),

		"InputField.Name":          because(computed),
		"InputField.Type":          because(computed),
		"List.Outputs":             because(computed),
		"FlagSettings.ClashPrefix": because(computed),
		"InputField.Kind":          because(computed),
		"InputField.Choices":       because(computed),
		"InputField.HasDefault":    because(computed),
		"InputField.Default":       because(computed),

		"Command.Name":              refused(onCommand("other", "-x", func(c *commandspec.Command) { c.Name = "other -x" }), onCommand("other", "also the group", func(c *commandspec.Command) { c.Name = "w" })),
		"Command.Aliases":           refused(onCommand("ws", "Aliases", func(c *commandspec.Command) { c.Aliases = []string{"a b"} })),
		"Command.Kind":              refused(onCommand("ws", "Kind", func(c *commandspec.Command) { c.Kind = "nope" }), onCommand("ws", "the document is a query", func(c *commandspec.Command) { c.Kind = commandspec.KindMutation })),
		"Command.Field":             refused(onCommand("ws", "nope", func(c *commandspec.Command) { c.Field = "nope" })),
		"Command.Summary":           because(freeText),
		"Command.Doc":               because(freeText),
		"Command.Examples":          because(freeText),
		"Command.Hidden":            because(anyBool),
		"Command.Sensitive":         because(anyBool),
		"Command.Returns":           refused(onCommand("ws", "Returns", func(c *commandspec.Command) { c.Returns = "[Page!]!" })),
		"Command.List":              because("how the answer reads; an object is a list too where Output.From finds one"),
		"Command.Document":          refused(onCommand("ws", "Document: it is empty", func(c *commandspec.Command) { c.Document = "" }), onCommand("ws", "nope", func(c *commandspec.Command) { c.Document = "{ nope }" })),
		"Command.SelectPlaceholder": refused(onCommand("ws", "SelectPlaceholder", func(c *commandspec.Command) { c.SelectPlaceholder = "nope" })),
		"Command.Values":            refused(onCommand("ws", "nope", func(c *commandspec.Command) { c.Values = []string{"nope"} })),
		"Command.Secrets":           refused(onCommand("ws", "Secrets", func(c *commandspec.Command) { c.Secrets = "nope" })),
		"Command.SecretPaths":       because(computed),
		"Command.SecretWhen":        because(computed),
		"Command.SelectSecrets":     because(computed),
		"AnswerTypes.Lists":         because(computed),
		"AnswerTypes.Any":           because(computed),
		"AnswerTypes.Scalars":       because(computed),
		"Command.NoFlags":           refused(onCommand("ws", "NoFlags", func(c *commandspec.Command) { c.NoFlags = []string{"nope"} })),

		"CustomSpec.Mode": refused(onCommand("ws", "Mode", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: "nope"} }), onCommand("ws", "mode add", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeAdd} })),
		"CustomSpec.Passthrough": refused(onCommand("ws", "Passthrough", func(c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Passthrough: true}
		})),
		"CustomSpec.Positional": refused(onCommand("ws", "Positional", func(c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Positional: []string{"A"}}
		})),
		"CustomSpec.MoreArgs": refused(onCommand("ws", "MoreArgs", func(c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, MoreArgs: true}
		})),
		"CustomSpec.Select": refused(onCommand("ws", "Select", func(c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Select: true}
		})),
		"CustomFlag.Type":     customFlag("Type", commandspec.CustomFlag{Type: "nope"}),
		"CustomFlag.Doc":      because(freeText),
		"CustomFlag.Short":    customFlag("Short", commandspec.CustomFlag{Type: commandspec.CustomFlagBool, Short: "nn"}),
		"CustomFlag.Required": because(anyBool),
		"CustomFlag.Choices":  customFlag("Choices", commandspec.CustomFlag{Type: commandspec.CustomFlagInt, Choices: []string{"a"}}),

		"Confirm.Message": refused(confirms("{nope}", commandspec.Confirm{Message: "Drop {nope}?"})),
		"Confirm.When":    refused(confirms("no variable", commandspec.Confirm{When: ".nope"}), confirms("force", commandspec.Confirm{When: `.force == "yes"`})),
		"Confirm.If": refused(onCommand("drop", "cannot be written", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{If: func(map[string]any) bool { return true }}
		})),
		"Confirm.Match": refused(confirms("nope", commandspec.Confirm{Match: "nope"}), confirms("force", commandspec.Confirm{Match: "force"})),

		"CommandOutput.Default":    refused(onCommand("ws", "Default", func(c *commandspec.Command) { c.Output = &commandspec.CommandOutput{Default: "nope"} })),
		"CommandOutput.FormatFlag": refused(onCommand("ws", "flag name", func(c *commandspec.Command) { c.Output = &commandspec.CommandOutput{FormatFlag: "--f"} })),
		"CommandOutput.FormatShort": refused(onCommand("ws", "FormatShort", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{FormatFlag: "format", FormatShort: "ff"}
		}), onCommand("ws", "FormatShort", func(c *commandspec.Command) { c.Output = &commandspec.CommandOutput{FormatShort: "f"} })),
		"CommandOutput.Formats": refused(onCommand("ws", "nope", func(c *commandspec.Command) { c.Output = &commandspec.CommandOutput{Formats: []string{"nope"}} })),
		"CommandOutput.From": refused(onCommand("ws", ".nope", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: ".nope", Columns: commandspec.Columns("id")}
		})),

		"Arg.Name":     refused(onArg("ws", "limit", "has no Name", func(a *commandspec.Arg) { a.Name = "" })),
		"Arg.Var":      refused(onArg("ws", "limit", "nope", func(a *commandspec.Arg) { a.Var = "nope" })),
		"Arg.Field":    refused(onArg("set", "in.count", "nope", func(a *commandspec.Arg) { a.Field = "nope" })),
		"Arg.Type":     refused(onArg("ws", "limit", "Type: it is empty", func(a *commandspec.Arg) { a.Type = "" })), // another one: Arg.Kind is checked against the document's
		"Arg.Kind":     refused(onArg("ws", "limit", "Kind", func(a *commandspec.Arg) { a.Kind = "nope" }), onArg("ws", "limit", "Kind", func(a *commandspec.Arg) { a.Kind = commandspec.ArgBool })),
		"Arg.List":     refused(onArg("ws", "limit", "List", func(a *commandspec.Arg) { a.List = true })),
		"Arg.Required": refused(onArg("set", "text", "it is required, and nothing can give it", func(a *commandspec.Arg) { a.Flag = "" })),
		"Arg.Needs":    because(computed),
		"Arg.Default": refused(
			onArg("ws", "limit", "Default", func(a *commandspec.Arg) { a.Default, a.SendDefault = "ten", true }),
			onArg("set", "mode", "Default", func(a *commandspec.Arg) { a.Default, a.SendDefault = "NOPE", true })),
		"Arg.SendDefault":   because(anyBool),
		"Arg.Choices":       refused(onArg("set", "mode", "Choices", func(a *commandspec.Arg) { a.Choices = []string{"NOPE"} })),
		"Arg.Flag":          refused(onArg("ws", "limit", "flag name", func(a *commandspec.Arg) { a.Flag = "--limit" })),
		"Arg.Short":         refused(onArg("ws", "limit", "Short", func(a *commandspec.Arg) { a.Short = "-" })),
		"Arg.Positional":    refused(onArg("ws", "limit", "position", func(a *commandspec.Arg) { a.Positional = 2 })),
		"Arg.Variadic":      refused(onArg("ws", "limit", "variadic", func(a *commandspec.Arg) { a.Positional, a.Variadic = 1, true })),
		"Arg.Secret":        refused(onArg("ws", "limit", "secret", func(a *commandspec.Arg) { a.Secret = true })),
		"Arg.File":          refused(onArg("ws", "limit", "File", func(a *commandspec.Arg) { a.File = true })),
		"BoolMap.Flag":      refused(onArg("set", "mode", "flag name", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "--r", True: "MERGE", False: "REPLACE"} })),
		"BoolMap.True":      refused(onArg("set", "mode", "NOPE", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{True: "NOPE", False: "MERGE"} }), onArg("ws", "limit", "Bool", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{True: "1", False: "2"} })),
		"BoolMap.False":     refused(onArg("set", "mode", "NOPE", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{True: "MERGE", False: "NOPE"} })),
		"Invert.Flag":       refused(onArg("set", "on", "flag name", func(a *commandspec.Arg) { a.Invert = &commandspec.Invert{Flag: "--off"} }), onArg("ws", "tag", "Invert", func(a *commandspec.Arg) { a.Invert = &commandspec.Invert{Flag: "off"} })),
		"ArgSource.Value":   refused(onArg("ws", "tag", "nope", func(a *commandspec.Arg) { a.Source = &commandspec.ArgSource{Value: "nope"} })),
		"ArgSource.Resolve": refused(onArg("ws", "tag", "nope", func(a *commandspec.Arg) { a.Source = &commandspec.ArgSource{Resolve: "nope"} })),
		"Arg.Global":        refused(onArg("ws", "limit", "Global", func(a *commandspec.Arg) { a.Global = "nope" })),
		"Arg.FlagYields":    because(computed),
		"Arg.HiddenFlag":    because("harmless on an argument with no flag to hide"),
		"Arg.Doc":           because(freeText),
	}

	keys := map[string]bool{}
	settingKeys(reflect.TypeFor[Config](), keys)
	settingKeys(reflect.TypeFor[commandspec.List](), keys)
	for _, k := range sortedKeys(keys) {
		if s, ok := settings[k]; !ok || (len(s.wrong) == 0) == (s.why == "") {
			t.Errorf("setting %s: needs wrong settings generation refuses, or the reason one cannot be known there", k)
		}
	}
	dir := t.TempDir()
	schema := filepath.Join(dir, "s.graphql")
	if err := os.WriteFile(schema, []byte(fitsSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	build := func(set func(cfg *Config, m *Model)) string {
		cfg := Config{Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Naming: Naming{Command: GroupVerb()}}
		set(&cfg, nil)
		res, err := Build(cfg, Hook(named), Hook(func(m *Model) error {
			// Every command in one group beside the ones the cases name.
			m.Field("me").Name = "w me"
			set(&cfg, m)
			return nil
		}))
		if err != nil {
			return err.Error()
		}
		return strings.Join(res.Summary.Notes, "\n")
	}
	plain := build(func(*Config, *Model) {})
	if !strings.Contains(plain, "--limit is the API's argument limit") {
		t.Fatal(plain)
	}
	for _, k := range sortedKeys(settings) {
		if !keys[k] {
			t.Errorf("setting %s: no such exported field", k)
		}
		for i, w := range settings[k].wrong {
			said := strings.Join(slices.DeleteFunc(strings.Split(build(w.set), "\n"), func(l string) bool {
				return slices.Contains(strings.Split(plain, "\n"), l)
			}), "\n")
			if !strings.Contains(said, w.want) {
				t.Errorf("setting %s, wrong setting %d: want %q refused or noted, got %.300q", k, i+1, w.want, said)
			}
		}
	}
}

func customFlag(want string, f commandspec.CustomFlag) setting {
	return refused(onModel(want, func(m *Model) {
		m.Commands = append(m.Commands, &commandspec.Command{Name: "sail", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"n": &f}}})
	}))
}

// settingKeys collects "Type.Field" of every exported field a setting can
// be in, through pointers, lists and maps; a field that only holds more
// settings (List.Commands) is walked, not listed.
func settingKeys(t reflect.Type, keys map[string]bool) {
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		in := f.Type
		for slices.Contains([]reflect.Kind{reflect.Pointer, reflect.Slice, reflect.Map}, in.Kind()) {
			in = in.Elem()
		}
		if in.Kind() != reflect.Struct {
			keys[t.Name()+"."+f.Name] = true
			continue
		}
		at := in.Name() + ".*"
		if !keys[at] {
			keys[at] = true
			settingKeys(in, keys)
			delete(keys, at)
		}
	}
}
