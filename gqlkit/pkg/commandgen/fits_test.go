package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const fitsSDL = `
enum Mode { REPLACE MERGE }
scalar Any
input In { mode: Mode! count: Int text: String on: Boolean sub: Sub }
input Sub { mode: Mode text: String! }
type W { id: ID! name: String! mode: Mode owner: W }
type Page { items: [W!]! names: [String!]! next: String nextObj: W more: Boolean total: Int }
type Query {
  me: W
  org(slug: String!, region: String): W
  ws(limit: Int, offset: Int, cursor: String, page: Int, tag: String): Page!
  plain(limit: Int, offset: Int): [W!]!
}
type Mutation {
  drop(id: ID!, force: Boolean = false, note: String): Boolean!
  other: W
  set(id: ID!, n: Int!, f: Float, mode: Mode!, on: Boolean!, text: String!, any: Any, tags: [String!], modes: [Mode!], in: In): W
}`

// fitCase sets something the schema, the document or the settings beside
// it cannot satisfy (want: in the error), or can (""); note is in the
// summary's notes instead, where only a run can tell.
type fitCase struct {
	name       string
	set        func(m *Model) error
	want, note string
}

func runFits(t *testing.T, sdl string, cases []fitCase) {
	t.Helper()
	for _, tc := range cases {
		res, err := gen(t, sdl, Hook(named), Hook(tc.set))
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: refused: %v", tc.name, err)
		case tc.want != "" && err == nil:
			t.Errorf("%s: passes generation, want %q", tc.name, tc.want)
		case tc.want != "" && !strings.Contains(err.Error(), tc.want):
			t.Errorf("%s: error %q does not say %q", tc.name, err, tc.want)
		case tc.note != "" && !strings.Contains(strings.Join(res.Summary.Notes, "\n"), tc.note):
			t.Errorf("%s: want the note %q, got %q", tc.name, tc.note, res.Summary.Notes)
		}
	}
}

// edit is a hook on the command of a field.
func edit(field string, f func(c *commandspec.Command)) func(m *Model) error {
	return func(m *Model) error {
		return m.Edit(field, func(c *commandspec.Command) error { f(c); return nil })
	}
}

// Blind test 6 (H11): a document a hook wrote was checked against the
// schema only, so a flag whose variable it left out did nothing (the
// variable went to a document that never used it), and a variable no
// argument sends failed every run.
func TestAHooksDocumentTakesTheArguments(t *testing.T) {
	t.Parallel()
	doc := func(text string, more ...func(m *Model, c *commandspec.Command)) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field("drop")
			c.Document = text
			for _, f := range more {
				f(m, c)
			}
			return nil
		}
	}
	without := func(names ...string) func(m *Model, c *commandspec.Command) {
		return func(_ *Model, c *commandspec.Command) {
			var kept []*commandspec.Arg
			for _, a := range c.Args {
				if !strings.Contains(strings.Join(names, " "), a.Name) {
					kept = append(kept, a)
				}
			}
			c.Args = kept
		}
	}
	before := func(m *Model, _ *commandspec.Command) {
		m.Hooks.Before = []commandspec.HookRef{{Hook: "h", Commands: []string{"drop"}}}
	}
	const (
		full = "mutation($id: ID!, $force: Boolean, $note: String) { drop(id: $id, force: $force, note: $note) }"
		some = "mutation($id: ID!) { drop(id: $id) }"
	)
	runFits(t, fitsSDL, []fitCase{
		{"every argument", doc(full), "", ""},
		{"an argument taken out with its variable", doc(some, without("force", "note")), "", ""},
		{"a flag taken away, never sent", doc(some, func(_ *Model, c *commandspec.Command) { c.Arg("force").Flag, c.Arg("note").Flag = "", "" }), "", ""},
		{"an optional variable nothing sends", doc("mutation($id: ID!, $x: String) { drop(id: $id, note: $x) }", without("force", "note")), "", ""},
		{"a required variable with a default", doc("mutation($id: ID!, $x: String! = \"a\") { drop(id: $id, note: $x) }", without("force", "note")), "", ""},
		{"variables left out", doc(some), "Document: it has no variable $force, so what --force gives is never used; it has $id", ""},
		{"a variable no argument sends", doc("mutation($vid: ID!) { drop(id: $vid) }", without("id", "force", "note")), "Document: it needs $vid, which no argument sends", ""},
		{"both ways round", doc("mutation($vid: ID!) { drop(id: $vid) }", without("force", "note")), "Document: it has no variable $id", ""},
		{"a before hook may change both", doc("mutation($vid: ID!) { drop(id: $vid) }", before), "", "Document: it has no variable $id"},
		{"another root field", doc("mutation { other { id } }", without("id", "force", "note")), `Document: it does not answer "drop"; it answers other`, ""},
		{"the field under another name", doc("mutation($id: ID!) { gone: drop(id: $id) }", without("force", "note")), `Document: it does not answer "drop"; it answers gone`, ""},
		{"another field under its name", doc("mutation { drop: other { id } }", without("id", "force", "note"), func(_ *Model, c *commandspec.Command) { c.Returns = "W" }), "", ""},
		{"a list where Returns says one", doc("query { drop: plain { id } }", without("id", "force", "note"), func(_ *Model, c *commandspec.Command) { c.Returns, c.Kind = "W", commandspec.KindQuery }), "Returns: W is one value, and the document answers a list ([W!]!)", ""},
		{"a filled argument", doc(some, without("note"), func(m *Model, c *commandspec.Command) {
			_ = m.Fill(c, "force", "f")
		}), "Document: it has no variable $force, so what the value f gives is never used", ""},
	})
}

// Blind test 6 (H17): a switch, a file, an inverted flag, a kind or a list
// on an argument of a type that cannot take what it sends passed, and
// every use of the flag was refused by the server. Every way to send ×
// every type of argument, a field of an input object and a list too.
func TestWhatAnArgumentSendsFitsItsType(t *testing.T) {
	t.Parallel()
	boolMap := func(yes, no string) func(a *commandspec.Arg) {
		return func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: a.Flag, True: yes, False: no} }
	}
	kind := func(k string) func(a *commandspec.Arg) {
		return func(a *commandspec.Arg) { a.Kind, a.Choices = k, nil }
	}
	ways := []struct {
		name string
		set  func(a *commandspec.Arg)
		fits string // the arguments it fits
		says string
	}{
		{"nothing", func(*commandspec.Arg) {}, "id n f mode on text any tags modes in.mode in.count in.text in.on", ""},
		{"File", func(a *commandspec.Arg) { a.File = true }, "id text any tags in.text", "File: it sends the file's text"},
		{"Invert", func(a *commandspec.Arg) { a.Invert = &commandspec.Invert{Flag: a.Flag} }, "on any in.on", "Invert: "},
		{"BoolMap of the enum", boolMap("REPLACE", "MERGE"), "id mode text any in.mode in.text", "Bool: "},
		{"BoolMap of others", boolMap("REPLACES", "MERGE"), "id text any in.text", ""},
		{"Kind string", kind(commandspec.ArgString), "id mode text any tags modes in.mode in.text", "Kind string: it sends text"},
		{"Kind int", kind(commandspec.ArgInt), "id n f any in.count", "Kind int: it sends a number"},
		{"Kind bool", kind(commandspec.ArgBool), "on any in.on", "Kind bool: it sends true or false"},
		{"Kind time", kind(commandspec.ArgTime), "id text any tags in.text", "Kind time: it sends text"},
		{"Kind json", kind(commandspec.ArgJSON), "any", "Kind json: it sends any JSON value"},
		{"List", func(a *commandspec.Arg) { a.List = true }, "any tags modes", "List: it sends a list"},
	}
	for _, w := range ways {
		for _, name := range strings.Fields(ways[0].fits) {
			fits := strings.Contains(" "+w.fits+" ", " "+name+" ")
			var typ string
			_, err := gen(t, fitsSDL, Hook(named), Hook(func(m *Model) error {
				a := m.Field("set").Arg(name)
				w.set(a)
				typ = a.Type
				return nil
			}))
			switch {
			case fits && err != nil:
				t.Errorf("%s on %s: refused: %v", w.name, name, err)
			case !fits && err == nil:
				t.Errorf("%s on %s: passes generation", w.name, name)
			case !fits && (!strings.Contains(err.Error(), "argument "+name+": ") || !strings.Contains(err.Error(), w.says)):
				t.Errorf("%s on %s (%s): error %q does not say %q", w.name, name, typ, err, w.says)
			}
		}
	}
	arg := func(name string, f func(a *commandspec.Arg)) func(m *Model) error {
		return edit("set", func(c *commandspec.Command) { f(c.Arg(name)) })
	}
	runFits(t, fitsSDL, []fitCase{
		{"a switch value the enum lost", arg("mode", boolMap("REPLACES", "MERGE")), `Bool: it sends "REPLACES", which Mode does not have; it has REPLACE, MERGE`, ""},
		{"a switch on a number says its type", arg("n", boolMap("1", "2")), "Bool: it sends text, and the type is Int!", ""},
		{"choices of the enum", arg("mode", func(a *commandspec.Arg) { a.Choices = []string{"MERGE"} }), "", ""},
		{"a choice the enum lacks", arg("mode", func(a *commandspec.Arg) { a.Choices = []string{"MERGE", "NO"} }), `Choices: it has "NO", which Mode does not have`, ""},
		{"choices of a text", arg("text", func(a *commandspec.Arg) { a.Choices = []string{"a", "b"} }), "", ""},
	})
}

// A before hook, or the handler that stands for the command, may make text
// of the object a flag took: generation notes it.
func TestAnObjectForTextWithGoCode(t *testing.T) {
	t.Parallel()
	const says = "argument text: Kind object: it sends a JSON object, and the type is String!"
	object := func(more func(m *Model, c *commandspec.Command)) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field("set")
			c.Arg("text").Kind = commandspec.ArgObject
			more(m, c)
			return nil
		}
	}
	runFits(t, fitsSDL, []fitCase{
		{"nothing makes text of it", object(func(*Model, *commandspec.Command) {}), says, ""},
		{"a before hook", object(func(m *Model, c *commandspec.Command) {
			m.Hooks.Before = append(m.Hooks.Before, commandspec.HookRef{Hook: "text", Commands: []string{c.Name}})
		}), "", says},
		{"a handler", object(func(_ *Model, c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		}), "", says},
	})
}

// TestEveryKindFitsItsType (blind test 8, J33): every kind × every built-in
// type, an enum, a custom scalar and an input object, one and listed. A
// kind no value of which the type takes is refused (an object for text, a
// fraction for a whole number, an enum with no choices), and so is json,
// which sends anything, on a type of one kind (J79); one of which only some
// are is noted. TestWhatAnArgumentSendsFitsItsType tried six kinds, and
// took json as fitting everything.
func TestEveryKindFitsItsType(t *testing.T) {
	t.Parallel()
	const sdl = "enum E { A B } scalar X input O { a: Int } type Query { q(v: %s): Int }"
	// refused ("-") and noted ("~") of each type; the rest fit.
	want := map[string]string{
		"String":  "-int -float -bool -object -json",
		"ID":      "-bool -object ~float -json",
		"Int":     "-string -bool -enum -time -date -float -object -json",
		"Float":   "-string -bool -enum -time -date -object -json",
		"Boolean": "-string -int -float -enum -time -date -object -json",
		"E":       "-int -float -bool -time -date -object -json",
		"X":       "",
		"O":       "-string -int -float -bool -enum -time -date",
	}
	for typ, says := range want {
		for _, shape := range []string{"%s", "%s!", "[%s!]", "[%s]!"} {
			for _, kind := range commandspec.ArgKindValues {
				for _, choices := range [][]string{nil, {"A", "B"}} {
					if choices != nil && kind != commandspec.ArgEnum {
						continue
					}
					full := fmt.Sprintf(shape, typ)
					res, err := gen(t, fmt.Sprintf(sdl, full), Hook(func(m *Model) error {
						c := m.Field("q")
						a := c.Arg("v")
						if a == nil {
							a = c.Whole("v")
						}
						a.Kind, a.Choices = kind, choices
						return nil
					}))
					refused := strings.Contains(says, "-"+kind) || kind == commandspec.ArgEnum && choices == nil
					switch noted := err == nil && strings.Contains(strings.Join(res.Summary.Notes, "\n"), "Kind "+kind+": "); {
					case refused != (err != nil):
						t.Errorf("Kind %s with choices %v on %s: refused %v, want %v: %v", kind, choices, full, err != nil, refused, err)
					case refused && !strings.Contains(err.Error(), "argument v: "):
						t.Errorf("Kind %s on %s: %v does not name the argument", kind, full, err)
					case !refused && noted != strings.Contains(says, "~"+kind):
						t.Errorf("Kind %s on %s: noted %v, want %v: %s", kind, full, noted, !noted, res.Summary.Notes)
					}
				}
			}
		}
	}
}

// Blind test 6 (H18): a required argument left with no way to give it
// passed, and every run was refused with no way named.
func TestARequiredArgumentHasAWayIn(t *testing.T) {
	t.Parallel()
	const none = "argument id: it is required, and nothing can give it"
	id := func(f func(c *commandspec.Command, a *commandspec.Arg)) func(m *Model) error {
		return edit("drop", func(c *commandspec.Command) { f(c, c.Arg("id")) })
	}
	runFits(t, fitsSDL, []fitCase{
		{"no flag", id(func(_ *commandspec.Command, a *commandspec.Arg) { a.Flag = "" }), none, ""},
		{"no flag, hidden command", id(func(c *commandspec.Command, a *commandspec.Arg) { a.Flag, c.Hidden = "", true }), "", ""},
		{"no flag, replaced command", id(func(c *commandspec.Command, a *commandspec.Arg) {
			a.Flag, c.Custom = "", &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		}), none, ""},
		{"no flag, by position", id(func(_ *commandspec.Command, a *commandspec.Arg) { a.Flag, a.Positional = "", 1 }), "", ""},
		{"no flag, a default", id(func(_ *commandspec.Command, a *commandspec.Arg) { a.Flag, a.Default = "", "x" }), "", ""},
		{"no flag, filled", func(m *Model) error { return m.Fill(m.Field("drop"), "id", "wid") }, "", ""},
		{"optional with no flag", edit("drop", func(c *commandspec.Command) { c.Arg("note").Flag = "" }), "", ""},
		{"a source of nothing", id(func(_ *commandspec.Command, a *commandspec.Arg) { a.Source = &commandspec.ArgSource{} }), "argument id: Source: it names no value and no resolver", ""},
		{"a hidden flag", id(func(_ *commandspec.Command, a *commandspec.Arg) { a.HiddenFlag = true }), "", "argument id: it is required, and HiddenFlag keeps --id out of help"},
		{"a field the whole object gives", func(m *Model) error {
			c := m.Field("set")
			c.Arg("in.mode").Flag = ""
			return nil
		}, "", ""},
	})
	// A required object with no flag at all.
	const obj = `input I { a: String! } type Query { q(in: I!): Boolean }`
	bare := func(keep string) func(m *Model) error {
		return edit("q", func(c *commandspec.Command) {
			for _, a := range c.Args {
				if string(a.Kind) != keep {
					a.Flag = ""
				}
			}
		})
	}
	runFits(t, obj, []fitCase{
		{"object, no flags", bare(""), "it is required, and nothing can give it", ""},
		{"object, the whole flag", bare(commandspec.ArgObject), "", ""},
		{"object, its field's flag", bare(commandspec.ArgString), "", ""},
	})
}

// Blind test 6 (H16): a lookup that can never answer passed: a Pick of a
// field its query does not select, a variable nothing fills, a NotFound
// placeholder that prints as typed.
func TestALookupCanAnswer(t *testing.T) {
	t.Parallel()
	fallback := func(query, pick string) func(m *Model) error {
		return func(m *Model) error {
			m.Values = map[string]*commandspec.Value{"v": {Fallback: &commandspec.Fallback{Query: query, Pick: pick}}, "slug": {}}
			return nil
		}
	}
	resolve := func(r commandspec.Resolve, more ...func(m *Model, c *commandspec.Command)) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field("drop")
			m.Values = map[string]*commandspec.Value{"slug": {}, "area": {Default: commandspec.Ptr("eu")}}
			m.Arguments = map[string]*commandspec.ListBinding{"wid": {Resolve: &r}}
			c.Arg("id").Source, c.Arg("id").Flag = &commandspec.ArgSource{Resolve: "wid"}, ""
			c.Values = append(c.Values, "slug", "area")
			for _, f := range more {
				f(m, c)
			}
			return nil
		}
	}
	const org = "query($slug: String!) { org(slug: $slug) { id name owner { id } } }"
	uses := []string{"slug"}
	runFits(t, fitsSDL, []fitCase{
		{"fallback", fallback("{ me { id } }", ".me.id"), "", ""},
		{"fallback of another value", fallback(org, ".org.id"), "", ""},
		{"fallback, two candidates", fallback("{ me { id owner { id } } }", ".me.id // .me.owner.id"), "", ""},
		{"fallback, a field not selected", fallback("{ me { id } }", ".me.idd"), `Values["v"].Fallback.Pick .me.idd: the document does not select "idd"; it has id`, ""},
		{"fallback, another root", fallback("{ me { id } }", ".org.id"), `does not select "org"; it has me`, ""},
		{"fallback, an object", fallback("{ me { id owner { id } } }", ".me.owner"), "Fallback.Pick .me.owner: .me.owner is an object (W), not one plain value", ""},
		{"fallback, a list", fallback("{ plain { id } }", ".plain"), ".plain is a list ([W!]!), not one plain value", ""},
		{"fallback, a variable of no value", fallback("query($a: String!) { org(slug: $a) { id } }", ".org.id"), `Values["v"].Fallback.Query: it needs $a, which no value gives; the values are slug, v`, ""},
		{"fallback, itself", fallback("query($v: String!) { org(slug: $v) { id } }", ".org.id"), "fallbacks need each other in a circle: v > v", ""},
		{"fallback, an optional variable of no value", fallback("query($slug: String!, $a: String) { org(slug: $slug, region: $a) { id } }", ".org.id"), "", "Fallback.Query: it has $a, which no value gives; it is never sent"},
		{"resolver", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org.id", NotFound: "no org {slug}"}), "", ""},
		{"resolver, a value it does not name", resolve(commandspec.Resolve{Query: org, Pick: ".org.id"}), "", ""},
		{"resolver, a field not selected", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org.mode"}), `Arguments["wid"].Resolve.Pick .org.mode: the document does not select "mode"; it has id, name, owner (W has it`, ""},
		{"resolver, an object", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org"}), ".org is an object (W), and argument id of drop is ID!", ""},
		{"resolver, true or false for an ID", resolve(commandspec.Resolve{Uses: uses, Query: "query($slug: String!) { ws(tag: $slug) { more } }", Pick: ".ws.more"}), "Resolve.Pick .ws.more: .ws.more is a boolean (Boolean), and argument id of drop is ID!", ""},
		{"resolver, a misspelt variable", resolve(commandspec.Resolve{Uses: uses, Query: "query($slugg: String!) { org(slug: $slugg) { id } }", Pick: ".org.id"}), "Resolve.Query: it needs $slugg, which no value gives", ""},
		{"resolver, a misspelt placeholder", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org.id", NotFound: "no {slugg}"}), "Resolve.NotFound: {slugg} is not in Uses (slug); it would print as typed", ""},
		{"resolver no argument uses", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org.id"}, func(m *Model, c *commandspec.Command) {
			c.Arg("id").Source, c.Arg("id").Flag = nil, "id"
		}), "", `Arguments["wid"]: no argument's Source names it`},
		{"resolver, a value the command does not list", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org.id"}, func(_ *Model, c *commandspec.Command) { c.Values = nil }), "", ""},
		{"resolver, a value whose flag is an argument's", resolve(commandspec.Resolve{Uses: uses, Query: org, Pick: ".org.id"}, func(_ *Model, c *commandspec.Command) {
			c.Values = nil
			c.Args = append(c.Args, &commandspec.Arg{Name: "tag", Var: "id", Type: "ID", Kind: commandspec.ArgString, Flag: "slug"})
		}), "", "--slug is a flag of its own on this command, so it does not give the value slug that fills an argument"},
		{"resolver, a value with a default the command does not list", resolve(commandspec.Resolve{Uses: []string{"slug", "area"}, Query: org, Pick: ".org.id", NotFound: "no org in {area}"}, func(_ *Model, c *commandspec.Command) { c.Values = []string{"slug"} }), "", ""},
	})
	// Where a list or an object is taken, the lookup may give one.
	runFits(t, fitsSDL, []fitCase{{"a list for a list", func(m *Model) error {
		c := m.Field("set")
		m.Arguments = map[string]*commandspec.ListBinding{"tags": {Resolve: &commandspec.Resolve{Query: "{ plain { name } }", Pick: "[.plain[].name]"}}}
		c.Arg("tags").Source, c.Arg("tags").Flag = &commandspec.ArgSource{Resolve: "tags"}, ""
		return nil
	}, "", ""}})
}

// Blind test 6 (H27): only that the document selects the paging paths was
// checked, not what they hold, nor what the arguments take.
func TestPagingPartsAreWhatPagingReads(t *testing.T) {
	t.Parallel()
	ws := func(f func(p *commandspec.PagingSpec)) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field("ws")
			// The page's object is only selected when it is asked for.
			c.Document = strings.Replace(c.Document, "names", "names nextObj { id }", 1)
			if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"}); err != nil {
				return err
			}
			f(c.Paging)
			return nil
		}
	}
	page := func(f func(p *commandspec.PagingSpec)) func(m *Model) error {
		return ws(func(p *commandspec.PagingSpec) {
			*p = commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "limit", TotalPages: ".total", Items: ".items"}
			f(p)
		})
	}
	runFits(t, fitsSDL, []fitCase{
		{"cursor", ws(func(*commandspec.PagingSpec) {}), "", ""},
		{"cursor with HasNext", ws(func(p *commandspec.PagingSpec) { p.HasNext, p.Max = ".more", 50 }), "", ""},
		{"items a run works out", ws(func(p *commandspec.PagingSpec) { p.Items = "[.items[] | select(.name != \"\")]" }), "", ""},
		{"page", page(func(*commandspec.PagingSpec) {}), "", ""},
		{"items not selected", ws(func(p *commandspec.PagingSpec) { p.Items = ".itemz" }), `Paging.Items .itemz: the document does not select "itemz"`, ""},
		{"items a number", ws(func(p *commandspec.PagingSpec) { p.Items = ".total" }), "Paging.Items .total: .total is a number (Int), not a list", ""},
		{"items the page object", ws(func(p *commandspec.PagingSpec) { p.Items = "." }), "Paging.Items .: . is an object (Page), not a list", ""},
		{"next a list", ws(func(p *commandspec.PagingSpec) { p.Next = ".names" }), "Paging.Next .names: .names is a list ([String!]!), not text or a number", ""},
		{"next a boolean", ws(func(p *commandspec.PagingSpec) { p.Next = ".more" }), "Paging.Next .more: .more is a boolean (Boolean), not text or a number", ""},
		{"has next a number", ws(func(p *commandspec.PagingSpec) { p.HasNext = ".total" }), "Paging.HasNext .total: .total is a number (Int), not a boolean", ""},
		{"total pages a text", page(func(p *commandspec.PagingSpec) { p.TotalPages = ".next" }), "Paging.TotalPages .next: .next is text (String), not a number", ""},
		{"an argument that is not there", ws(func(p *commandspec.PagingSpec) { p.Cursor = "curs" }), "Paging.Cursor: no argument curs; the command has limit, offset, cursor, page, tag", ""},
		{"a size that is a text", ws(func(p *commandspec.PagingSpec) { p.Limit = "tag" }), "Paging.Limit: argument tag is String, not a number", ""},
		{"a page that is a text", page(func(p *commandspec.PagingSpec) { p.Page = "tag" }), "Paging.Page: argument tag is String, not a number", ""},
		{"one argument twice", page(func(p *commandspec.PagingSpec) { p.Page = "limit" }), "Paging.Limit: it is the argument of Paging.Page too, limit", ""},
		{"a negative max", ws(func(p *commandspec.PagingSpec) { p.Max = -1 }), "Paging.Max: -1; it must be 0 (no known limit) or more", ""},
	})
	runFits(t, fitsSDL, []fitCase{
		{"offset", func(m *Model) error { return page2(m, "limit", "offset") }, "", ""},
		{"offset and limit one argument", func(m *Model) error { return page2(m, "limit", "limit") }, "Paging.Limit: it is the argument of Paging.Offset too, limit", ""},
	})
}

func page2(m *Model, limit, offset string) error {
	return m.Page(m.Field("plain"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: limit, Offset: offset})
}

// Blind test 6 (H20): FillAll and Config.Scalars with a name nothing has
// did nothing, silently; after a schema rename the app's main value filled
// nothing.
func TestNamesThatNothingHas(t *testing.T) {
	t.Parallel()
	runFits(t, fitsSDL, []fitCase{
		{"FillAll", func(m *Model) error { return m.FillAll("id", "wid") }, "", ""},
		{"FillAll of no argument", func(m *Model) error { return m.FillAll("wid", "wid") }, `FillAll: no command has an argument "wid"; they have any, cursor, f, force, id`, ""},
		{"FillAll of a whole object with fields", func(m *Model) error { return m.FillAll("in", "x") }, `no command has an argument "in"`, ""},
	})
	for _, tc := range []struct {
		scalars map[string]string
		want    string
	}{
		{map[string]string{"Any": commandspec.ArgTime}, ""},
		{map[string]string{"any": commandspec.ArgTime}, `Config.Scalars["any"]: the schema has no scalar of that name; it has Any`},
		{map[string]string{"W": commandspec.ArgTime}, `Config.Scalars["W"]: W is an object type, not a scalar`},
		{map[string]string{"In": commandspec.ArgJSON}, ""},
		{map[string]string{"In": commandspec.ArgString}, `Config.Scalars["In"]: In is an input object type, not a scalar`},
		{map[string]string{"Mode": commandspec.ArgString}, ""},
		{map[string]string{"ID": commandspec.ArgInt}, ""},
	} {
		_, err := genWith(t, fitsSDL, Config{Scalars: tc.scalars}, Hook(named))
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%v: want %q, got %v", tc.scalars, tc.want, err)
		}
	}
}
