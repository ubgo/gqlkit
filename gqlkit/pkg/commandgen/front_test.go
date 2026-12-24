package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// frontSDL has every shape the settings of a hook are checked against.
const frontSDL = `
scalar Time
scalar JSON
enum Color { RED BLUE }
enum Case { low LOW }
type Query {
  widget(id: ID!, workspaceId: ID!): Widget
  widgets(workspaceId: ID!, color: Color, limit: Int, offset: Int, tags: [String!], since: Time, big: Boolean): Page!
  names: [String!]!
  feed(page: Paged = {size: 2, dir: DESC}, first: Paged = {}, open: Paged, none: Paged = null, deep: Deep): Page!
}
type Mutation {
  createWidget(input: WidgetInput!, filter: Filter, meta: JSON, note: String): Widget!
  deleteWidget(id: ID!, workspaceId: ID!, note: String): Boolean!
  moveWidget(from: Place, to: Place, page: Paged = {size: 3}): Boolean!
}
type Widget { id: ID! name: String! color: Color token: String! shown: Boolean! owner: Owner }
type Owner { name: String! }
type Page { rows: [Widget!]! total: Int! next: String more: Boolean! note: String }
input WidgetInput { name: String! workspaceId: ID! color: Color = RED case: Case count: Int style: Style key: String }
input Style { width: Int! border: Color }
input Filter { teamId: ID kind: String! }
input Place { id: ID room: String }
input Paged { size: Int = 5 at: Int dir: String }
input Deep { page: Paged = {size: 2} open: Paged }
`

// front runs the generator up to the code: the model and what hooks made of
// it, or the fault.
func front(t *testing.T, sdl string, cfg Config, opts ...Option) (*Model, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(path, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := loadSchema([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return newGenerator(schema, cfg, &o).build("cmdlist")
}

// steps runs the calls of a hook and stops at the first error.
func steps(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func scalars() Config {
	return Config{Naming: Naming{Command: GroupVerb()}, Scalars: map[string]string{"Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON}}
}

func offsets() commandspec.PagingSpec {
	return commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows", Total: "total"}
}

// arg makes a hook that changes one argument.
func arg(field, name string, change func(a *commandspec.Arg)) func(*Model) error {
	return func(m *Model) error {
		return m.Edit(field, func(c *commandspec.Command) error {
			a, err := argOf("test", c, name)
			if err == nil {
				change(a)
			}
			return err
		})
	}
}

func pagedFeed(limit, offset string) func(*Model) error {
	return func(m *Model) error {
		return m.Page(m.Field("feed"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: limit, Offset: offset, Items: "rows"})
	}
}

// A page written into an object is fine where the schema gives the object no
// default, and no other field of it one that nobody decided.
func TestPagingInAnObject(t *testing.T) {
	t.Parallel()
	cfg := scalars()
	cfg.InputObjects.Flatten = commandspec.Ptr(2)
	size := func(m *Model) error { m.Field("feed").Arg("open.size").Default = 5; return nil }
	for limit, hook := range map[string]func(*Model) error{"open.size": pagedFeed("open.size", "open.at"), "none.size": both(pagedFeed("none.size", "open.at"), size)} {
		if _, err := front(t, frontSDL, cfg, Hook(hook)); err != nil {
			t.Errorf("%s: %v", limit, err)
		}
	}
	if _, err := front(t, frontSDL, cfg, Hook(both(pagedFeed("deep.open.size", "open.at"), size))); err == nil || !strings.Contains(err.Error(), "Paging.Limit makes the object deep") {
		t.Errorf("deep.open.size: %v", err)
	}
}

// both runs hooks in order.
func both(hooks ...func(*Model) error) func(*Model) error {
	return func(m *Model) error {
		for _, h := range hooks {
			if err := h(m); err != nil {
				return err
			}
		}
		return nil
	}
}

// TestConflicts has every row of the design's list of conflicts, and each way
// to reach it: the message names the command, the argument and both settings.
func TestConflicts(t *testing.T) {
	t.Parallel()
	type spec = commandspec.Arg
	fill := func(field, name, code string) func(*Model) error {
		return func(m *Model) error { return m.Fill(m.Field(field), name, code) }
	}
	set := func(field, name string, v any) func(*Model) error {
		return func(m *Model) error { return m.Set(m.Field(field), name, v) }
	}
	word := func(field, name string) func(*Model) error {
		return func(m *Model) error { return m.Positional(m.Field(field), name) }
	}
	page := func(p commandspec.PagingSpec) func(*Model) error {
		return func(m *Model) error { return m.Page(m.Field("widgets"), p) }
	}
	edit := func(field string, f func(c *commandspec.Command)) func(*Model) error {
		return func(m *Model) error { f(m.Field(field)); return nil }
	}
	confirm := func(message string, with map[string]string, when string) func(*Model) error {
		return edit("deleteWidget", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: message, With: with, If: when} })
	}
	out := func(field string, o commandspec.CommandOutput) func(*Model) error {
		return edit(field, func(c *commandspec.Command) { c.Output = &o })
	}
	add := func(name string, x commandspec.CustomSpec) func(*Model) error {
		return func(m *Model) error {
			x.Mode = commandspec.ModeAdd
			m.Add(&commandspec.Command{Name: name, Custom: &x})
			return nil
		}
	}
	secret := func(a *spec) { a.Secret = true }
	for _, tc := range []struct {
		name string
		hook func(*Model) error
		want []string
	}{
		{"C1 Default", arg("createWidget", "input", func(a *spec) { a.Default = `{"name":"a","workspaceId":"w"}` }), []string{"widget create", "Default of the object input", "input.name", "--name"}},
		{"C1 Fill", fill("createWidget", "input", "Input"), []string{`Fill("Input") of the object input`, "--name"}},
		{"C1 Set", set("createWidget", "filter", map[string]any{"kind": "a"}), []string{"Set of the object filter", "filter.teamId"}},
		{"a ListVerb no command has", func(m *Model) error { m.ListVerb = "ls"; return nil }, []string{"ListVerb", `"ls"`}},
		{"C2", both(arg("createWidget", "filter", func(a *spec) { a.Default = map[string]any{"kind": "a"} }), arg("createWidget", "filter.kind", func(a *spec) { a.Default = "b" })), []string{"Default of the object filter and Default of its field filter.kind"}},
		{"C3 Positional", both(arg("deleteWidget", "note", secret), word("deleteWidget", "note")), []string{"widget delete", "note", "Secret and Positional"}},
		{"C3 Default", arg("deleteWidget", "note", func(a *spec) { a.Secret, a.Default = true, "x" }), []string{"Secret and Default"}},
		{"C3 File", arg("deleteWidget", "note", func(a *spec) { a.Secret, a.File = true, true }), []string{"Secret and File"}},
		{"C3 Bool", arg("deleteWidget", "note", func(a *spec) { a.Secret, a.Bool = true, &commandspec.BoolMap{True: "a", False: "b"} }), []string{"Secret and Bool"}},
		{"C3 Invert", arg("widgets", "big", func(a *spec) { a.Secret, a.Invert = true, &commandspec.Invert{} }), []string{"Secret and Invert"}},
		{"C3 Choices", arg("deleteWidget", "note", func(a *spec) { a.Secret, a.Choices = true, []string{"a"} }), []string{"Secret and Choices"}},
		{"Secret on any JSON", arg("createWidget", "meta", secret), []string{"meta", "Secret is for one text, and it is JSON", "Ctx.ReadSecret"}},
		{"C4 File Bool", arg("deleteWidget", "note", func(a *spec) { a.File, a.Bool = true, &commandspec.BoolMap{True: "a", False: "b"} }), []string{"note has both File and Bool"}},
		{"C4 Bool Invert", arg("widgets", "big", func(a *spec) { a.Bool, a.Invert = &commandspec.BoolMap{}, &commandspec.Invert{} }), []string{"Bool and Invert"}},
		{"C4 File Invert", arg("widgets", "big", func(a *spec) { a.File, a.Invert = true, &commandspec.Invert{} }), []string{"File and Invert"}},
		{"C5 Fill Positional", both(fill("widget", "id", "ID"), word("widget", "id")), []string{"widget get", `Fill("ID") and Positional`}},
		{"C5 Fill Default", both(fill("deleteWidget", "note", "Note"), arg("deleteWidget", "note", func(a *spec) { a.Default = "x" })), []string{`Fill("Note") and Default`}},
		{"C5 Fill Secret", both(fill("deleteWidget", "note", "Note"), arg("deleteWidget", "note", secret)), []string{`Fill("Note") and Secret`}},
		{"C5 Set Positional", both(set("widget", "id", "a"), word("widget", "id")), []string{"Set and Positional"}},
		{"C5 Set Default", both(set("deleteWidget", "note", "a"), arg("deleteWidget", "note", func(a *spec) { a.Default = "x" })), []string{"Set and Default"}},
		{"C5 Set Secret", both(set("deleteWidget", "note", "a"), arg("deleteWidget", "note", secret)), []string{"Set and Secret"}},
		{"C5 Fill then Set", both(fill("widget", "id", "ID"), set("widget", "id", "a")), []string{"id", `Fill("ID") and Set`}},
		{"C5 Set then Fill", both(set("widget", "id", "a"), fill("widget", "id", "ID")), []string{"id", `Set and Fill("ID")`}},
		{"C5 FillAll after Fill", both(fill("widget", "workspaceId", "Other"), func(m *Model) error { return m.FillAll("workspaceId", "WorkspaceID") }), []string{"widget get", `Fill("Other") and FillAll("WorkspaceID")`}},
		{"C5 two Fills", both(fill("widget", "id", "A"), fill("widget", "id", "B")), []string{`Fill("A") and Fill("B")`}},
		{"C6 Fill", both(page(offsets()), fill("widgets", "offset", "Offset")), []string{"widget list", "offset", `Fill("Offset")`, "Paging.Offset"}},
		{"C6 Set", both(page(offsets()), set("widgets", "limit", 5)), []string{"limit", "Set", "Paging.Limit"}},
		{"C6 Default", both(page(offsets()), arg("widgets", "limit", func(a *spec) { a.Default = 5 })), []string{"Default", "Paging.Limit"}},
		{"C6 Secret", both(page(offsets()), arg("widgets", "limit", secret)), []string{"Secret", "Paging.Limit"}},
		{"C20 size", pagedFeed("page.size", "open.at"), []string{"command feed", "Paging.Limit", "argument page.size is a field of page, which has a default", "size:2"}},
		{"C20 position", pagedFeed("open.size", "page.at"), []string{"Paging.Offset", "argument page.at is a field of page", "a page would replace all of it"}},
		{"C20 an empty default", pagedFeed("first.size", "open.at"), []string{"first.size is a field of first"}},
		{"C20 a deeper object", pagedFeed("deep.page.size", "open.at"), []string{"deep.page.size is a field of deep.page"}},
		{"C7 no position", page(commandspec.PagingSpec{Style: "offset", Limit: "limit", Items: "rows"}), []string{"names no Offset", "limit Int, offset Int"}},
		{"C7 no items", page(commandspec.PagingSpec{Style: "offset", Offset: "offset"}), []string{"command widget list: Paging.Items", "rows [Widget!]!"}},
		{"C7 no such argument", page(commandspec.PagingSpec{Style: "offset", Offset: "skip", Items: "rows"}), []string{"no argument skip", "offset Int"}},
		{"C7 wrong type of argument", page(commandspec.PagingSpec{Style: "offset", Offset: "color", Items: "rows"}), []string{"argument color is Color", "cannot be a position"}},
		{"C7 no such field", page(commandspec.PagingSpec{Style: "offset", Offset: "offset", Items: "rows", Total: "count"}), []string{"Paging.Total", `no field "count"`, "total Int!"}},
		{"C7 wrong type of field", page(commandspec.PagingSpec{Style: "offset", Offset: "offset", Items: "rows", Total: "note"}), []string{"Paging.Total: note is String", "cannot be a number of items"}},
		{"C7 items as jq", page(commandspec.PagingSpec{Style: "offset", Offset: "offset", Items: ".rows"}), []string{`".rows" is not a path of fields`, "rows [Widget!]!"}},
		{"C7 items that are a dot", page(commandspec.PagingSpec{Style: "offset", Offset: "offset", Items: "."}), []string{`"." is not a path of fields`}},
		{"C7 items no list", page(commandspec.PagingSpec{Style: "offset", Offset: "offset", Items: "total"}), []string{"total is no list", "rows"}},
		{"C7 relay without pageInfo", page(commandspec.PagingSpec{Style: "relay", Cursor: "offset", Items: "rows"}), []string{"pageInfo"}},
		{"C7 no Next", page(commandspec.PagingSpec{Style: "cursor", Cursor: "offset", Items: "rows"}), []string{"names no Next", "next String"}},
		{"C8 two arguments", arg("widgets", "color", func(a *spec) { a.Flag = "offset" }), []string{"widget list", "--offset", "argument color", "argument offset"}},
		{"C8 short", both(arg("widgets", "color", func(a *spec) { a.Short = "x" }), arg("widgets", "tags", func(a *spec) { a.Short = "x" })), []string{"-x", "argument color", "argument tags"}},
		{"H19 a letter that is none", arg("widgets", "color", func(a *spec) { a.Short = "-" }), []string{"widget list", `argument color: Short "-" must be one ASCII letter or digit`}},
		{"H19 of a format flag", out("widget", commandspec.CommandOutput{FormatFlag: "format", FormatShort: "="}), []string{"Output.FormatFlag", `Short "="`}},
		{"H19 of a command of the app", add("x", commandspec.CustomSpec{Flags: map[string]*commandspec.CustomFlag{"a": {Type: "bool", Short: "$"}}}), []string{"Custom.Flags", `Short "$"`}},
		{"C8 runner", arg("widgets", "color", func(a *spec) { a.Flag = "jq" }), []string{"--jq", "argument color", "runner"}},
		{"C8 runner short", arg("widgets", "color", func(a *spec) { a.Short = "o" }), []string{"-o", "argument color", "runner"}},
		{"C8 help", arg("widgets", "color", func(a *spec) { a.Flag = "help" }), []string{"--help", "cobra's help"}},
		{"C9 commands", func(m *Model) error { return steps(m.Rename("widget", "a b"), m.Rename("names", "a b")) }, []string{`"a b"`, "query widget", "query names"}},
		{"C9 alias", edit("widget", func(c *commandspec.Command) { c.Aliases = []string{"list"} }), []string{`"widget list"`, "query widget", "query widgets"}},
		{"C9 group alias", func(m *Model) error {
			m.Groups = map[string][]string{"widget": {"box"}}
			return m.Rename("names", "box")
		}, []string{`"box"`, `Groups["widget"]`}},
		{"C10 nothing", confirm("Delete {ident}?", nil, ""), []string{"widget delete", "{ident}", "id, workspaceId, note"}},
		{"C10 argument and word", confirm("Delete {id}?", map[string]string{"id": "Name"}, ""), []string{"{id}", "Confirm.With", "argument id"}},
		{"C10 two fields", edit("moveWidget", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "To {room}?"} }), []string{"{room}", "from.room", "to.room"}},
		{"C10 secret", both(confirm("Note {note}?", nil, ""), arg("deleteWidget", "note", secret)), []string{"{note} is a secret"}},
		{"C10 unused word", confirm("Delete {id}?", map[string]string{"name": "Name"}, ""), []string{`Confirm.With has the word "name"`}},
		{"C11 Default int", arg("widgets", "limit", func(a *spec) { a.Default = "many" }), []string{"limit: Default", `"many" is not a whole number`}},
		{"C11 Default range", arg("widgets", "limit", func(a *spec) { a.Default = 3000000000 }), []string{"limit: Default 3000000000"}},
		{"C11 Set enum", set("widgets", "color", "GREEN"), []string{"color: Set", "RED, BLUE"}},
		{"C11 enum in two cases", set("createWidget", "input.case", "Low"), []string{"input.case: Set", "low, LOW"}},
		{"C11 field", arg("createWidget", "meta", func(a *spec) { a.Default = "draft" }), []string{"meta: Default", "is not JSON"}},
		{"C11 age", arg("widgets", "since", func(a *spec) { a.Default = "7d" }), []string{"since: Default", "is an age", "m.Fill"}},
		{"C11 blank ID", set("widget", "id", " "), []string{"id: Set", "is empty"}},
		{"C12 column", out("widget", commandspec.CommandOutput{Columns: commandspec.Columns("nme")}), []string{"widget get", "Output.Columns: NME", ".nme", "a row has color, id, name"}},
		{"P29 column of the environment", out("widget", commandspec.CommandOutput{Columns: commandspec.Columns("ID=$ENV.ID")}), []string{"widget get", "$ENV"}},
		{"P29 rows of the environment", out("names", commandspec.CommandOutput{From: `[env]`, Columns: commandspec.Columns("name")}), []string{"name list", "$ENV"}},
		{"C12 nested column", out("widget", commandspec.CommandOutput{Columns: commandspec.Columns("owner.nme")}), []string{".owner.nme"}},
		{"C12 From", out("widgets", commandspec.CommandOutput{From: "row"}), []string{`Output.From ".row"`, "no such field"}},
		{"C12 From finds none", out("widgets", commandspec.CommandOutput{From: `.rows | map(select(.color == "GREEN"))`}), []string{"finds no rows"}},
		{"C12 column of made rows", out("names", commandspec.CommandOutput{From: `[.[] | {name: .}]`, Columns: commandspec.Columns("nme")}), []string{"name list", ".nme", "a row has name"}},
		{"C12 made rows with a typed column", out("names", commandspec.CommandOutput{From: `[.[] | {name: .}]`, Columns: []commandspec.Column{commandspec.ColumnFromFunc("A", "Cell")}}), []string{"needs rows with a type"}},
		{"C12 jq that fails", out("names", commandspec.CommandOutput{From: `[.[] | .name]`}), []string{"Output.From", "does not fit the answer"}},
		{"C12 foreign", out("widgets", commandspec.CommandOutput{From: "rows", Define: map[string]*commandspec.Format{"env": {Kind: "keyvalue", Key: "id", Value: "name", Text: "x"}}}), []string{`Define["env"].Text`, "template"}},
		{"C12 key", out("widgets", commandspec.CommandOutput{From: "rows", Define: map[string]*commandspec.Format{"env": {Kind: "keyvalue", Key: "kee", Value: "name"}}}), []string{`Define["env"].Key`, ".kee"}},
		{"C12 template", out("widget", commandspec.CommandOutput{Define: map[string]*commandspec.Format{"card": {Kind: "template", Text: "{{.nme}}"}}}), []string{`Define["card"]`, "nme"}},
		{"C12 after Select", both(func(m *Model) error { return m.Select(m.Field("widget"), "id") }, out("widget", commandspec.CommandOutput{Columns: commandspec.Columns("name")})), []string{".name", "a row has id"}},
		{"C13 Default", out("widget", commandspec.CommandOutput{Default: "crad"}), []string{`Output.Default is "crad"`, "json, table, yaml"}},
		{"C13 Formats", out("widget", commandspec.CommandOutput{Formats: []string{"json", "csv"}}), []string{`"csv"`, "no such format"}},
		{"C13 NoFlags limit", both(page(offsets()), edit("widgets", func(c *commandspec.Command) { c.NoFlags = []string{"limit"} })), []string{"NoFlags drops --limit", "Paging"}},
		{"C13 NoFlags yes", both(confirm("", nil, ""), edit("deleteWidget", func(c *commandspec.Command) { c.NoFlags = []string{"yes"} })), []string{"NoFlags drops --yes", "Confirm"}},
		{"C14 field", func(m *Model) error { m.Secrets.Fields = []string{"Widget.tokn"}; return nil }, []string{"Secrets.Fields", "Widget.tokn"}},
		{"C14 When", func(m *Model) error {
			m.Secrets.Fields, m.Secrets.When = []string{"Widget.token"}, map[string]string{"Widget.token": "name"}
			return nil
		}, []string{"Secrets.When", `no Boolean field "name"`}},
		{"C15 no Go name", fill("widget", "id", "widgetID"), []string{"widget get", `"widgetID" is not an exported Go name`}},
		{"C15 two types", both(fill("widget", "id", "Value"), fill("widgets", "limit", "Value")), []string{"Code.Value", "widget get", "widget list", "commands.ID", "int"}},
		{"C15 two conditions", both(confirm("", nil, "Risky"), edit("moveWidget", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{If: "Risky"} })), []string{"Code.Risky", "widget delete", "widget move"}},
		{"C16 range", func(m *Model) error { m.Errors.Exits = map[string]string{"40": "x"}; return nil }, []string{`Errors.Exits["40"]`, "64 to 113"}},
		{"C16 twice", func(m *Model) error { m.Errors.Exits = map[string]string{"70": "x", "070": "y"}; return nil }, []string{"70 twice", `"y"`, `"x"`}},
		{"C16 no name", func(m *Model) error { m.Errors.Exact = map[string]int{"LOCKED": 70}; return nil }, []string{`Errors.Exact["LOCKED"]`, "no name"}},
		{"C17 wrap paging", both(page(offsets()), edit("widgets", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: "wrap"} })), []string{"widget list", "wrap and paging"}},
		{"C17 wrap flags", edit("widget", func(c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: "wrap", Flags: map[string]*commandspec.CustomFlag{"a": {Type: "bool"}}}
		}), []string{"wrap and Custom.Flags"}},
		{"C17 wrap words", edit("widget", func(c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: "wrap", Positional: []string{"A"}}
		}), []string{"wrap and Custom.Positional"}},
		{"C17 wrap passthrough", edit("widget", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: "wrap", Passthrough: true} }), []string{"wrap and Custom.Passthrough"}},
		{"OwnRequest of a command of the app", add("x", commandspec.CustomSpec{OwnRequest: true}), []string{"command x", "Custom.OwnRequest is for a wrapper"}},
		{"C17 add paging", func(m *Model) error {
			p := offsets()
			m.Add(&commandspec.Command{Name: "x", Custom: &commandspec.CustomSpec{Mode: "add"}, Paging: &p})
			return nil
		}, []string{"command x", "add and paging"}},
		{"C18", fill("createWidget", "filter.teamId", "TeamID"), []string{"widget create", "filter.teamId", "filter.kind", "FillWhenGiven"}},
		{"C21 Fill", fill("createWidget", "input.style.border", "Border"), []string{"widget create", `argument input.style.border: Fill("Border")`, "one object deep at most", `m.Fill(c, "input.style", ...)`, "ModeAdd"}},
		{"C21 FillWhenGiven", func(m *Model) error { return m.FillWhenGiven(m.Field("createWidget"), "input.style.border", "Border") }, []string{`input.style.border: FillWhenGiven("Border")`, "one object deep"}},
		{"C21 FillAll", func(m *Model) error { return m.FillAll("input.style.border", "Border") }, []string{`input.style.border: FillAll("Border")`, "one object deep"}},
		{"C21 Set", set("createWidget", "input.style.width", 2), []string{"input.style.width: Set", "one object deep"}},
		{"C21 Default with its flag", arg("createWidget", "input.style.width", func(a *spec) { a.Default = 2 }), []string{"input.style.width: Default", "one object deep"}},
		{"C23 offset", page(commandspec.PagingSpec{Style: "offset", Limit: "limit", Offset: "limit", Items: "rows"}), []string{"widget list", "Paging.Limit and Paging.Offset both name the argument limit"}},
		{"C23 page", page(commandspec.PagingSpec{Style: "page", Limit: "limit", Page: "limit", HasNext: "more", Items: "rows"}), []string{"Paging.Limit and Paging.Page both name"}},
		{"C23 cursor", page(commandspec.PagingSpec{Style: "cursor", Limit: "limit", Cursor: "limit", Next: "next", Items: "rows"}), []string{"Paging.Limit and Paging.Cursor both name"}},
		{"C24", both(page(offsets()), edit("widgets", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Read {limit}?"} })), []string{"widget list", "Confirm.Message: {limit}", "Paging.Limit"}},
		{"C24 the object around it", both(pagedFeed("open.size", "open.at"), edit("feed", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Read {open}?"} })), []string{"Confirm.Message: {open}", "Paging.Limit"}},
		{"L7 Fill Choices", both(fill("deleteWidget", "note", "Note"), arg("deleteWidget", "note", func(a *spec) { a.Choices = []string{"a"} })), []string{"argument note", `Fill("Note") and Choices`, "no flag"}},
		{"L7 Fill File", both(fill("deleteWidget", "note", "Note"), arg("deleteWidget", "note", func(a *spec) { a.File = true })), []string{`Fill("Note") and File`, "no flag"}},
		{"L7 Fill Bool", both(fill("deleteWidget", "note", "Note"), arg("deleteWidget", "note", func(a *spec) { a.Bool = &commandspec.BoolMap{True: "a", False: "b"} })), []string{`Fill("Note") and Bool`, "no flag"}},
		{"L7 Set File", both(set("deleteWidget", "note", "a"), arg("deleteWidget", "note", func(a *spec) { a.File = true })), []string{"Set and File", "no flag"}},
		{"L10", func(m *Model) error { return m.Positional(m.Field("deleteWidget"), "note", "id") }, []string{"widget delete", "argument id is required", "optional word NOTE"}},
		{"M7 a default outside the choices, the schema's own too", arg("createWidget", "input.color", func(a *spec) { a.Default, a.Choices = "RED", []string{"BLUE"} }), []string{"input.color: Default", `"RED" is not one of its choices`}},
		{"C18 default object", fill("moveWidget", "page.size", "Size"), []string{"page.size", "default the schema gives the whole object"}},
		{"a Set beside its flag is named so", func(m *Model) error {
			if err := m.Set(m.Field("createWidget"), "filter.teamId", "t"); err != nil {
				return err
			}
			m.Field("createWidget").Arg("filter.teamId").Flag = "team"
			return nil
		}, []string{"argument filter.teamId: Set always sends"}},
		{"a FillWhenGiven in an object that is always there", func(m *Model) error {
			return steps(m.FillWhenGiven(m.Field("createWidget"), "input.key", "Value"), m.Fill(m.Field("widgets"), "limit", "Value"))
		}, []string{"Code.Value", `FillWhenGiven("Value")`}},
		{"--yes left out of a command of the app that asks", both(add("x", commandspec.CustomSpec{Asks: true}), func(m *Model) error { m.Command("x").NoFlags = []string{"yes"}; return nil }), []string{"NoFlags drops --yes, which Custom.Asks needs"}},
		{"C15 one wrapper of two commands", func(m *Model) error {
			w := &commandspec.CustomSpec{Mode: "wrap", Code: "Around"}
			m.Field("widget").Custom, m.Field("names").Custom = w, w
			return nil
		}, []string{"Code.Around", "WidgetGetArgs", "NameListArgs"}},
		{"C19 If", both(fill("widget", "id", "Risky"), confirm("", nil, "Risky")), []string{"Code.Risky", "Confirm.If", `Fill("Risky")`}},
		{"C19 With", confirm("Delete {w}?", map[string]string{"w": "Risky"}, "Risky"), []string{"Code.Risky", "Confirm.With w", "Confirm.If"}},
		{"C19 command", both(fill("widget", "id", "XCommand"), add("x", commandspec.CustomSpec{})), []string{"Code.XCommand", "Custom.Code"}},
		{"C12 typed column without a type", out("widgets", commandspec.CommandOutput{From: ".rows | map(select(.shown))", Columns: []commandspec.Column{commandspec.ColumnFromFunc("A", "Cell")}}), []string{"Output.Columns A", "needs rows with a type"}},
		{"C15 column of two commands", both(out("widget", commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromFunc("A", "Cell")}}), out("createWidget", commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromFunc("A", "Cell")}})), []string{"Code.Cell", "WidgetGetResult", "WidgetCreateResult"}},
		{"C14 object", func(m *Model) error { m.Secrets.Fields = []string{"Widget.owner"}; return nil }, []string{"Widget.owner is Owner, an object"}},
		{"Required changed", arg("deleteWidget", "id", func(a *commandspec.Arg) { a.Required = false }), []string{"widget delete", "argument id: Required is the schema's"}},
		{"a path as the default of a file", arg("deleteWidget", "note", func(a *commandspec.Arg) { a.File, a.Default = true, "./note.txt" }), []string{"argument note has both File and Default"}},
		{"a document named as a command", func(m *Model) error { return m.Document("WidgetList", "{ names }") }, []string{`m.Document("WidgetList")`, "command widget list has WidgetListOp"}},
		{"document", func(m *Model) error { return m.Document("Names", "{ nams }") }, []string{"Document Names does not fit the schema", "nams"}},
		{"added word", add("x", commandspec.CustomSpec{Positional: []string{"A...", "B"}}), []string{"command x", "must be the last"}},
		{"added names", add("x", commandspec.CustomSpec{Flags: map[string]*commandspec.CustomFlag{"a-b": {Type: "bool"}, "a_b": {Type: "bool"}}}), []string{"a-b and a_b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := scalars()
			cfg.InputObjects.Flatten = commandspec.Ptr(2)
			_, err := front(t, frontSDL, cfg, Hook(tc.hook))
			if err == nil {
				t.Fatal("generation passes")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the message does not say %q:\n%v", want, err)
				}
			}
		})
	}
}

// TestSettingsThatAgree guards the other side: what the design allows is not
// refused.
func TestSettingsThatAgree(t *testing.T) {
	t.Parallel()
	for name, hook := range map[string]func(*Model) error{
		"Fill after FillAll": func(m *Model) error {
			return steps(m.FillAll("workspaceId", "WorkspaceID"), m.Fill(m.Field("widget"), "workspaceId", "Other"))
		},
		"a fill beside a flag": func(m *Model) error {
			if err := m.Fill(m.Field("widget"), "workspaceId", "WorkspaceID"); err != nil {
				return err
			}
			m.Field("widget").Arg("workspaceId").Flag = "workspace"
			return nil
		},
		"a value in a fill and a question": func(m *Model) error {
			m.Field("deleteWidget").Confirm = &commandspec.Confirm{Message: "In {w}?", With: map[string]string{"w": "WorkspaceID"}}
			return m.FillAll("workspaceId", "WorkspaceID")
		},
		"a question before the fill of its function": func(m *Model) error {
			m.Field("widget").Confirm = &commandspec.Confirm{Message: "In {w}?", With: map[string]string{"w": "WorkspaceID"}}
			return m.Fill(m.Field("widgets"), "workspaceId", "WorkspaceID")
		},
		"a fill when the object is given": func(m *Model) error { return m.FillWhenGiven(m.Field("createWidget"), "filter.teamId", "TeamID") },
		"every required field filled": func(m *Model) error {
			return steps(m.Fill(m.Field("createWidget"), "filter.teamId", "TeamID"), m.Set(m.Field("createWidget"), "filter.kind", "x"))
		},
		"paging": func(m *Model) error { return m.Page(m.Field("widgets"), offsets()) },
		"rows of an enum value": func(m *Model) error {
			m.Field("widgets").Output = &commandspec.CommandOutput{From: `.rows | map(select(.color == "BLUE"))`}
			return nil
		},
		"rows made by jq": func(m *Model) error {
			m.Field("widgets").Output = &commandspec.CommandOutput{
				From:    `[.total as $n | .rows[] | . + {of: $n}, (.owner | {name, made: "yes"})]`,
				Columns: commandspec.Columns("name", "of", "made"),
			}
			return m.Select(m.Field("widgets"), "rows { id name owner { name } } total")
		},
		"rows made of a list": func(m *Model) error {
			m.Field("names").Output = &commandspec.CommandOutput{From: `[.[] | {name: .}]`, Columns: commandspec.Columns("name")}
			return nil
		},
		"an enum in another case": func(m *Model) error { return m.Set(m.Field("widgets"), "color", "red") },
		"a fill beside a flag with choices": func(m *Model) error {
			c := m.Field("deleteWidget")
			if err := m.Fill(c, "note", "Note"); err != nil {
				return err
			}
			c.Arg("note").Flag, c.Arg("note").Choices = "note", []string{"a", "b"}
			return nil
		},
		"an object one deep from the app": func(m *Model) error { return m.Fill(m.Field("createWidget"), "input.style", "Style") },
		"a word with a default before a later one": func(m *Model) error {
			m.Field("deleteWidget").Arg("workspaceId").Default = "w"
			return m.Positional(m.Field("deleteWidget"), "id", "workspaceId", "note")
		},
		"a whole object by its JSON": arg("createWidget", "filter.kind", func(a *commandspec.Arg) { a.Flag = "" }),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := front(t, frontSDL, scalars(), Hook(hook)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestSchemaClashes guards that a clash of the schema's own names is settled,
// not refused: the argument keeps its name and the runner's flag gives way.
func TestSchemaClashes(t *testing.T) {
	t.Parallel()
	m, err := front(t, `type Query { report(output: String!, user_id: ID, userId: ID, help: String): String }`, Config{})
	if err != nil {
		t.Fatal(err)
	}
	c := m.Field("report")
	var flags []string
	for _, a := range c.Args {
		flags = append(flags, a.Flag)
	}
	if got := strings.Join(flags, " "); got != "output user-id arg-user-id arg-help" {
		t.Errorf("flags %s", got)
	}
	if got := m.g.runnerName(c, commandspec.FlagOutput); got != "cli-output" {
		t.Errorf("the runner's --output is --%s", got)
	}
	if notes := strings.Join(m.g.makeSummary().Notes, "\n"); !strings.Contains(notes, "--cli-output") {
		t.Errorf("the summary does not say so:\n%s", notes)
	}
}

// TestAWrapperWithItsOwnRequest: --select and --show-secrets reach the generated
// request alone, so a wrapper that sends another has neither.
func TestAWrapperWithItsOwnRequest(t *testing.T) {
	t.Parallel()
	for _, own := range []bool{false, true} {
		m, err := front(t, frontSDL, scalars(), Hook(func(m *Model) error {
			m.Secrets.Fields = []string{"Widget.token"}
			m.Field("widget").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, OwnRequest: own}
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{commandspec.FlagSelect, commandspec.FlagShowSecrets} {
			if has := m.g.runnerName(m.Field("widget"), key) != ""; has == own {
				t.Errorf("OwnRequest %t: --%s is there: %t", own, key, has)
			}
		}
	}
}

// TestWhatAFlagIsSaidToDo: a command made to print its secrets still masks them
// in a table, so it has --show-secrets where it has one, and an inverted
// switch says its own default, not what it sends.
func TestWhatAFlagIsSaidToDo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(path, []byte(frontSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	code := func(formats ...string) string {
		cfg := scalars()
		cfg.Schema, cfg.Package = []string{path}, "list"
		res, err := Build(cfg, Filter(func(op *Operation) bool { return op.Name == "widgets" }), Hook(func(m *Model) error {
			m.Secrets.Fields = []string{"Widget.token"}
			c := m.Field("widgets")
			c.Secrets, c.Output = commandspec.SecretsShow, &commandspec.CommandOutput{Formats: formats}
			big := c.Arg("big")
			big.Invert, big.Default, big.Flag = &commandspec.Invert{Flag: "small"}, true, "small"
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		return string(res.Files["widget_gen.go"])
	}
	if text := code("json", "table"); !strings.Contains(text, "Select: true, Secrets: true") || !strings.Contains(text, "opposite of big (default false)") {
		t.Errorf("with a table:\n%s", text)
	}
	if text := code("json"); strings.Contains(text, "Select: true, Secrets: true") {
		t.Errorf("without a table:\n%s", text)
	}
}

// L4: a command whose Formats leave JSON out prints one of them by itself: it
// printed JSON in a pipe, which its -o refuses.
func TestDefaultFormatWithoutJSON(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		formats   []string
		has, says string
	}{
		{[]string{"table"}, `Default: "table"`, `"default": "table"`},
		{[]string{"yaml", "table"}, `Default: "table"`, `"default": "table"`},
		{[]string{"yaml"}, `Default: "yaml"`, `"default": "yaml"`},
		{[]string{"table", "json"}, `Terminal: "table"`, `"terminal": "table"`},
	} {
		res, err := buildFront(t, nil, func(m *Model) error {
			m.Field("names").Output = &commandspec.CommandOutput{Formats: c.formats}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		code := ""
		for name, text := range res.Files {
			if strings.HasSuffix(name, ".go") {
				code += string(text)
			}
		}
		if !strings.Contains(code, c.has) || !strings.Contains(string(res.Files["describe.json"]), c.says) {
			t.Errorf("%v: %s or %s is not written", c.formats, c.has, c.says)
		}
	}
}
