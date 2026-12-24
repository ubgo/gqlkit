package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestASettingLacksAPart (blind test 8, J79): a column with neither Path
// nor Func passed generation, and its table failed after every request;
// {Paging}'s style without its cursor read the first page alone. Every
// setting made of parts × each part missing: refused, naming the setting and
// the part, or allowed, with what a run does then.
func TestASettingLacksAPart(t *testing.T) {
	t.Parallel()
	on := func(field string, f func(c *commandspec.Command)) func(m *Model) {
		return func(m *Model) { f(m.Field(field)) }
	}
	arg := func(name string, f func(a *commandspec.Arg)) func(m *Model) {
		return on("set", func(c *commandspec.Command) { f(c.Arg(name)) })
	}
	paged := func(p commandspec.PagingSpec) func(m *Model) {
		return on("ws", func(c *commandspec.Command) {
			c.Document = `query($limit: Int, $offset: Int, $cursor: String, $page: Int, $tag: String) { ws(limit: $limit, offset: $offset, cursor: $cursor, page: $page, tag: $tag) { items { id } names next more total nextObj { id } } }`
			c.SelectPlaceholder = `items { id } names next more total nextObj { id }`
			c.Paging = &p
		})
	}
	out := func(o commandspec.CommandOutput) func(m *Model) {
		return on("ws", func(c *commandspec.Command) { c.Output = &o })
	}
	cols := func(cols ...commandspec.Column) func(m *Model) {
		return out(commandspec.CommandOutput{From: ".items", Columns: cols})
	}
	formats := func(f commandspec.Format) map[string]*commandspec.Format {
		return map[string]*commandspec.Format{"f": &f}
	}
	format := func(f commandspec.Format) func(m *Model) {
		return out(commandspec.CommandOutput{Define: formats(f)})
	}
	custom := func(cu commandspec.CustomSpec) func(m *Model) {
		return func(m *Model) {
			m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Custom: &cu})
		}
	}
	value := func(v commandspec.Value) func(m *Model) {
		return func(m *Model) {
			m.Values["v"] = &v
			if err := m.Fill(m.Field("ws"), "tag", "v"); err != nil {
				t.Error(err)
			}
		}
	}
	errs := func(e commandspec.Errors) func(m *Model) { return func(m *Model) { m.Errors = e } }
	hook := func(h commandspec.HookRef) func(m *Model) {
		return func(m *Model) { m.Hooks.Before = append(m.Hooks.Before, h) }
	}
	confirm := func(cf commandspec.Confirm) func(m *Model) {
		return on("drop", func(c *commandspec.Command) { c.Confirm = &cf })
	}
	const noShow = `column "X" has neither Path nor Func`
	x := commandspec.Column{Title: "X"}
	// want is in the error; with note, in a note of the summary; why says
	// what a run does without a part that may be left out.
	for _, tc := range []struct {
		name       string
		set        func(m *Model)
		want, note string
		why        string
	}{
		{"column", cols(commandspec.Column{Title: "ID", Path: ".id"}, x), "command ws list: Output: Columns[1]: " + noShow, "", ""},
		{"column under an after hook", func(m *Model) {
			cols(x)(m)
			m.Hooks.After = []commandspec.HookRef{{Hook: "h", Commands: []string{"*"}}}
		}, noShow, "", ""},
		{"Columns(X=)", cols(commandspec.Columns("X=")...), noShow, "", ""},
		{"Columns of no text", cols(commandspec.Columns("")...), "neither Path nor Func", "", ""},
		{"a command's format's column", format(commandspec.Format{Kind: commandspec.FormatTable, From: ".items", Columns: []commandspec.Column{x}}), "format f: Columns[0]: " + noShow, "", ""},
		{"the list's format's column", func(m *Model) {
			m.Output.Formats = formats(commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{x}})
		}, "format f: Columns[0]: " + noShow, "", ""},
		{"a column of a custom command", func(m *Model) {
			m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}, Output: &commandspec.CommandOutput{Columns: []commandspec.Column{x}}})
		}, "command probe: Output: Columns[0]: " + noShow, "", ""},
		{"column without Title", cols(commandspec.Column{Path: ".id"}), "", "", "its heading is blank"},
		{"no columns", out(commandspec.CommandOutput{}), "", "", "the table makes them of the rows"},
		{"no From", out(commandspec.CommandOutput{Columns: commandspec.Columns("id")}), `does not select "id"`, "", ""},
		{"format without Kind", format(commandspec.Format{}), "Kind", "", ""},
		{"keyvalue without Key", format(commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".items", Value: ".id"}), "needs Key and Value", "", ""},
		{"keyvalue without Value", format(commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".items", Key: ".id"}), "needs Key and Value", "", ""},
		{"lines without Path", format(commandspec.Format{Kind: commandspec.FormatLines}), "lines needs Path", "", ""},
		{"template without Text", format(commandspec.Format{Kind: commandspec.FormatTemplate}), "template needs Text", "", ""},
		{"table without columns", format(commandspec.Format{Kind: commandspec.FormatTable}), "", "", "the command's columns"},
		{"go without Name", format(commandspec.Format{Kind: commandspec.FormatGo}), "", "", "its key is the name"},
		{"FormatShort without FormatFlag", out(commandspec.CommandOutput{FormatShort: "f"}), "needs Output.FormatFlag", "", ""},

		{"value with nothing", value(commandspec.Value{Flag: commandspec.Ptr("")}), "", "", "the app's settings give it (Options.Value)"},
		{"fallback without Pick", value(commandspec.Value{Fallback: &commandspec.Fallback{Query: "{ me { id } }"}}), "needs Query and Pick", "", ""},
		{"fallback without Query", value(commandspec.Value{Fallback: &commandspec.Fallback{Pick: ".me.id"}}), "needs Query and Pick", "", ""},
		{"binding without Resolve", func(m *Model) { m.Arguments["ws.tag"] = &commandspec.ListBinding{} }, "needs Query and Pick", "", ""},
		{"resolver without Pick", func(m *Model) {
			m.Arguments["ws.tag"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "{ me { id } }"}}
		}, "needs Query and Pick", "", ""},
		{"source of nothing", arg("text", func(a *commandspec.Arg) { a.Source = &commandspec.ArgSource{} }), "names no value and no resolver", "", ""},

		{"hook without Commands", hook(commandspec.HookRef{Hook: "h"}), "no command glob", "", ""},
		{"hook without Hook", hook(commandspec.HookRef{Commands: []string{"*"}}), "hook name is required", "", ""},

		{"paging without Style", paged(commandspec.PagingSpec{Items: ".items"}), "Paging.Style", "", ""},
		{"paging without Items", paged(commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next"}), "Paging.Items is required", "", ""},
		{"relay without Cursor", paged(commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "limit", Next: ".next", HasNext: ".more", Items: ".items"}), "style relay needs Cursor and Next", "", ""},
		{"relay without Next", paged(commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "limit", Cursor: "cursor", HasNext: ".more", Items: ".items"}), "style relay needs Cursor and Next", "", ""},
		{"relay without HasNext", paged(commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"}), "", "", "a null Next ends it"},
		{"cursor without Cursor", paged(commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Next: ".next", Items: ".items"}), "style cursor needs Cursor and Next", "", ""},
		{"cursor without Next", paged(commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Items: ".items"}), "style cursor needs Cursor and Next", "", ""},
		{"cursor without Limit", paged(commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items"}), "", "", "the server's page size"},
		{"offset without Offset", paged(commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Items: ".items"}), "style offset needs Offset and Limit", "", ""},
		{"offset without Limit", paged(commandspec.PagingSpec{Style: commandspec.PagingOffset, Offset: "offset", Items: ".items"}), "style offset needs Offset and Limit", "", ""},
		{"page without Page", paged(commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "limit", Items: ".items"}), "style page needs Page", "", ""},
		{"page that knows no end", paged(commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Items: ".items"}), "to know where the pages end", "", ""},
		{"page by HasNext alone", paged(commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", HasNext: ".more", Items: ".items"}), "", "", "HasNext ends it"},

		{"confirm of nothing", confirm(commandspec.Confirm{}), "", "", "the runner's own question, always asked"},

		{"switch of nothing", arg("text", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "x"} }), `argument text: Bool: True and False are both ""`, "", ""},
		{"switch of one text", arg("text", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "x", True: "a", False: "a"} }), "Bool: True and False are both", "", ""},
		{"switch without True", arg("text", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "x", False: "a"} }), "Bool: it has no True", "", ""},
		{"switch without False", arg("text", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "x", True: "a"} }), "", "argument text: Bool: it has no False; --x=false sends an empty text", ""},
		{"switch without Flag", arg("text", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{True: "a", False: "b"} }), "", "", "the argument's flag"},
		{"inverted without Flag", arg("on", func(a *commandspec.Arg) { a.Invert = &commandspec.Invert{} }), "", "", "the argument's flag"},
		{"argument without Name", arg("text", func(a *commandspec.Arg) { a.Name = "" }), "it has no Name", "", ""},
		{"argument without Type", arg("text", func(a *commandspec.Arg) { a.Type = "" }), "argument text: Type: it is empty", "", ""},
		{"argument without Kind", arg("text", func(a *commandspec.Arg) { a.Kind = "" }), "argument text: Kind", "", ""},
		{"argument without Var", arg("text", func(a *commandspec.Arg) { a.Var = "" }), "it has no variable $", "", ""},
		{"an empty choice", arg("text", func(a *commandspec.Arg) { a.Choices = []string{"", "a"} }), "", "", "an empty text is a value the API may take"},
		{"a list as one JSON text", arg("tags", func(a *commandspec.Arg) { a.Kind, a.List = commandspec.ArgJSON, false }), "", "argument tags: Kind json: it takes the list as one JSON text", ""},
		{"JSON a hook turns into a number", func(m *Model) {
			arg("n", func(a *commandspec.Arg) { a.Kind = commandspec.ArgJSON })(m)
			hook(commandspec.HookRef{Hook: "h", Commands: []string{"*"}})(m)
		}, "", "argument n: Kind json: it sends any JSON value", ""},

		{"command without Document", on("ws", func(c *commandspec.Command) { c.Document = "" }), "command ws list: Document: it is empty", "", ""},
		{"command without Kind", on("ws", func(c *commandspec.Command) { c.Kind = "" }), "command ws list: Kind", "", ""},
		{"command without Field", on("ws", func(c *commandspec.Command) { c.Field = "" }), `does not answer ""`, "", ""},
		{"command without Returns", on("ws", func(c *commandspec.Command) { c.Returns = "" }), "", "", "the answer prints as it comes"},
		{"custom command without Custom", func(m *Model) {
			m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom})
		}, "needs Custom", "", ""},
		{"custom command without Mode", custom(commandspec.CustomSpec{}), "Custom.Mode", "", ""},
		{"a word without a name", custom(commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id", ""}}), "command probe: Custom.Positional[1]: it has no name", "", ""},
		{"custom flag without Type", custom(commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"n": {}}}), "Custom.Flags.n.Type", "", ""},

		{"exit without a name", errs(commandspec.Errors{Exits: map[string]string{"64": " "}}), "Errors.Exits.64: it has no name", "", ""},
		{"message without text", errs(commandspec.Errors{Messages: map[string]string{"X": ""}}), `Errors.Messages["X"]: it is empty`, "", ""},
		{"message for no code", errs(commandspec.Errors{Messages: map[string]string{"": "x"}}), `Errors.Messages[""]: it names no code`, "", ""},
		{"Exact for no code", errs(commandspec.Errors{Exact: map[string]int{"": 5}}), `Errors.Exact[""]: it names no code`, "", ""},
		{"Segment for no code", errs(commandspec.Errors{Segment: map[string]int{"": 5}}), `Errors.Segment[""]: it names no code`, "", ""},
		{"Prefix of no text", errs(commandspec.Errors{Prefix: map[string]int{"": 5}}), "", "", "every code no other one names"},
		{"secret without its condition", func(m *Model) {
			m.Secrets.Fields, m.Secrets.When = []string{"W.name"}, map[string]string{"W.name": ""}
		}, "Secrets.When", "", ""},
	} {
		if (tc.want == "" && tc.note == "") != (tc.why != "") {
			t.Errorf("%s: say what is refused or noted, or why it may be left out", tc.name)
		}
		res, err := gen(t, fitsSDL, Hook(named), Hook(func(m *Model) error { tc.set(m); return nil }))
		switch {
		case (tc.want != "") != (err != nil):
			t.Errorf("%s: %v; want %q refused", tc.name, err, tc.want)
		case err != nil && !strings.Contains(err.Error(), tc.want):
			t.Errorf("%s: %v; want %q", tc.name, err, tc.want)
		case err == nil && !strings.Contains(strings.Join(res.Summary.Notes, "\n"), tc.note):
			t.Errorf("%s: want the note %q, got %q", tc.name, tc.note, res.Summary.Notes)
		}
	}
}
