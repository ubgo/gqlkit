package commandgen

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// changeSDL is an API whose text each case of the test below edits: a
// query with its answer, a mutation with flags of every kind, and an
// input object two levels deep.
const changeSDL = `
enum Mode { MERGE REPLACE SKIP }
input Contact { email: String! phones: [Phone!] mode: Mode }
input Phone { number: String! kind: String }
type Boat { id: ID! label: String tags: String owner: Owner }
type Owner { id: ID! name: String email: String }
type Query {
  boat(id: ID!): Boat
  boats: [Boat!]!
  settings(harborId: ID!, limit: Int = 50): Boat
}
type Mutation {
  createBoat(name: String!, crew: Int, force: Boolean = false, mode: Mode, tags: [String!], contact: Contact): Boat
}`

// changeCase is one edit of the API or the app's settings and the lines
// it gives, each "kind | text", after keeps where scripts keep working;
// none is a change no script notices.
type changeCase struct {
	name     string
	old, cur string // the text replaced, and by what
	was, now func(m *Model) error
	want     []string
}

// keeps starts a line of the part that breaks no script.
const keeps = "keeps: "

// replace is a change of the schema alone.
func replace(name, old, cur string, want ...string) changeCase {
	return changeCase{name: name, old: old, cur: cur, want: want}
}

// set is a change of a hook alone, on the command of a field.
func set(name, field string, f func(m *Model, c *commandspec.Command), want ...string) changeCase {
	return changeCase{name: name, now: func(m *Model) error { f(m, m.Field(field)); return nil }, want: want}
}

// OnBoat and OtherBoat are conditions a list refers to.
func OnBoat(map[string]any) bool { return true }

func OtherBoat(map[string]any) bool { return false }

// Blind test 6 (H10): Changes missed most of what breaks a script after a
// regeneration: a value's flag gone, a new required field of an input
// object, a type, an enum value, a default, a field gone from the answer,
// an alias, a question. Every line a change gives is listed, and the
// changes no script notices give none.
func TestChangesReportWhatBreaksAScript(t *testing.T) {
	t.Parallel()
	const input = "required | boat create: --contact-json: "
	harbor := func(m *Model) error {
		m.Values = map[string]*commandspec.Value{"harbor": {Flag: commandspec.Ptr("harbor"), Short: "b"}}
		if len(m.Command("setting get").Args) > 0 && m.Command("setting get").Arg("harborId") != nil {
			return m.FillAll("harborId", "harbor")
		}
		return nil
	}
	confirm := func(c commandspec.Confirm) func(m *Model) error {
		return func(m *Model) error { m.Field("createBoat").Confirm = &c; return nil }
	}
	both := func(f func(m *Model) error, c changeCase) changeCase { c.was = f; c.now = hooks(f, c.now); return c }
	cases := []changeCase{
		{name: "a value's flag", old: "settings(harborId", cur: "settings(portId", was: harbor, now: harbor, want: []string{
			"flag-added | setting get: --port-id added, required",
			"flag-removed | setting get: --harbor removed",
		}},
		{name: "a value's short form", was: harbor, now: hooks(harbor, func(m *Model) error { m.Values["harbor"].Short = ""; return nil }), want: []string{
			"flag-removed | setting get: -b (--harbor) removed",
		}},
		{name: "a value's default", was: harbor, now: hooks(harbor, func(m *Model) error { m.Values["harbor"].Default = commandspec.Ptr("h1"); return nil }), want: []string{
			`default | setting get: --harbor is "h1" when left out, was not sent`,
		}},

		replace("a required nested field", "input Phone {", "input Phone { area: Int!", input+"phones[].area added, required"),
		replace("a required field", "input Contact {", "input Contact { role: String!", "flag-added | boat create: --role added, required when contact is given"),
		replace("a required field with a default", "input Contact {", "input Contact { role: String! = \"x\"", keeps+"flag-added | boat create: --role added"),
		replace("an optional field", "input Contact {", "input Contact { role: String", keeps+"flag-added | boat create: --role added"),
		replace("a field now required", "phones: [Phone!]", "phones: [Phone!]!", input+"phones is now required"),
		replace("a nested field gone", "kind: String }", "}", "flag-removed | boat create: --contact-json: phones[].kind removed"),
		replace("a nested field's type", "kind: String }", "kind: Int }", "type | boat create: --contact-json: phones[].kind takes Int, was String"),

		replace("a type", "crew: Int", "crew: String", "type | boat create: --crew takes String, was Int"),
		replace("a list", "boat(id: ID!)", "boat(id: [ID!]!)", keeps+"type | boat get: --id takes [ID], was ID"),
		replace("text for an ID", "boat(id: ID!)", "boat(id: String!)"),
		replace("no longer required", "name: String!, crew", "name: String, crew"),

		replace("an enum value", "MERGE REPLACE SKIP", "MERGE SKIP", "values | boat create: --contact-mode no longer takes REPLACE", "values | boat create: --mode no longer takes REPLACE"),
		replace("another enum value", "MERGE REPLACE SKIP", "MERGE REPLACE SKIP NEW"),
		{name: "an enum renamed", old: "Mode", cur: "Way"},

		replace("a default", "force: Boolean = false", "force: Boolean = true", "default | boat create: --force is true when left out, was false"),
		replace("another default", "limit: Int = 50", "limit: Int = 5", "default | setting get: --limit is 5 when left out, was 50"),
		replace("a default gone", "limit: Int = 50", "limit: Int", "default | setting get: --limit is not sent when left out, was 50"),

		replace("an answer field", "label: String", "title: String",
			"answer | boat create: the answer no longer holds label", "answer | boat get: the answer no longer holds label",
			"answer | boat list: the answer no longer holds label", "answer | setting get: the answer no longer holds label"),
		{name: "answer fields deprecated", old: "boat(id: ID!): Boat", cur: "boat(id: ID!): Crate", want: []string{"answer | boat get: the answer no longer holds tags, owner"}},
		replace("a list in the answer", "boat(id: ID!): Boat", "boat(id: ID!): Tagged", "answer | boat get: tags in the answer is a list, was one value"),
		{name: "the answer a list", old: "boat(id: ID!): Boat", cur: "boat(id: ID!): [Boat!]", now: func(m *Model) error {
			m.Field("boats").Name, m.Field("boat").Name = "boat list", "boat get"
			return nil
		}, want: []string{"answer | boat get: answers [Boat], was Boat"}},
		replace("a field with a flag no longer required", "email: String! phones", "email: String phones"),
		replace("a field with a flag now required", "mode: Mode }", "mode: Mode! }", "required | boat create: --contact-mode is now required when contact is given"),

		both(func(m *Model) error { m.Field("boat").Aliases = []string{"show"}; return nil }, set("an alias", "boat", func(_ *Model, c *commandspec.Command) { c.Aliases = nil }, `command-removed | boat get: alias "boat show" removed`)),
		both(func(m *Model) error { m.Groups = map[string][]string{"boat": {"b"}}; return nil }, set("a group's alias", "boat", func(m *Model, _ *commandspec.Command) { m.Groups = nil }, `command-removed | boat: alias "b" removed`)),
		set("a renamed command", "settings", func(_ *Model, c *commandspec.Command) { c.Name = "config get" }, keeps+"command-added | config get: added", "command-removed | setting get: removed"),
		set("a renamed command with its old name kept", "boat", func(_ *Model, c *commandspec.Command) { c.Name, c.Aliases = "boat show", []string{"get"} }, keeps+`command-added | boat show: added; "boat get" still runs it`),
		set("a renamed group with its old name kept", "settings", func(m *Model, c *commandspec.Command) {
			c.Name = "config get"
			m.Groups = map[string][]string{"config": {"setting"}}
		}, keeps+`command-added | config get: added; "setting get" still runs it`),
		both(func(m *Model) error { m.Field("boat").Aliases = []string{"show"}; return nil }, set("a command that takes an alias", "settings", func(m *Model, c *commandspec.Command) {
			m.Field("boat").Aliases = nil
			c.Name = "boat show"
		}, `command-added | boat show: added; it was an alias of "boat get"`, `command-removed | boat get: alias "boat show" now runs "boat show"`, "command-removed | setting get: removed")),

		set("a short form that moved", "createBoat", func(_ *Model, c *commandspec.Command) { c.Arg("crew").Short = "o" }, "flag-removed | boat create: -o is now --crew, was --output"),
		replace("a runner's flag taken that has a short form", "crew: Int", "crew: Int, output: String", keeps+"flag-added | boat create: --output added", "flag-removed | boat create: --output is now --cli-output"),
		set("a runner's flag off", "boat", func(_ *Model, c *commandspec.Command) { c.NoFlags = []string{commandspec.FlagJQ} }, "flag-removed | boat get: --jq removed"),
		replace("a runner's flag taken", "crew: Int", "crew: Int, json: String", keeps+"flag-added | boat create: --json added", "flag-removed | boat create: --json is now --cli-json"),
		set("a switch", "createBoat", func(_ *Model, c *commandspec.Command) {
			c.Arg("mode").Bool = &commandspec.BoolMap{True: "MERGE", False: "SKIP"}
		}, "type | boat create: --mode takes a switch, was Mode"),
		set("a custom flag's values", "boat", func(m *Model, _ *commandspec.Command) {
			m.Commands = append(m.Commands, &commandspec.Command{Name: "sail", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"to": {Type: commandspec.CustomFlagString, Choices: []string{"east"}}}}})
		}, "values | sail: --to takes only east"),

		{name: "a question", now: confirm(commandspec.Confirm{}), want: []string{"confirm | boat create: now asks to confirm; without a terminal it needs --yes"}},
		{name: "a question with a value", now: confirm(commandspec.Confirm{When: ".force", Match: "name"}), want: []string{"confirm | boat create: now asks to confirm when `.force`; without a terminal it needs --confirm with the value of --name"}},
		{name: "a question gone", was: confirm(commandspec.Confirm{}), want: []string{"confirm | boat create: no longer asks to confirm; --yes is gone"}},
		{name: "another condition", was: confirm(commandspec.Confirm{When: ".force"}), now: confirm(commandspec.Confirm{}), want: []string{"confirm | boat create: asks to confirm always, was when `.force`"}},
		{name: "a condition in code", was: confirm(commandspec.Confirm{If: OnBoat}), now: confirm(commandspec.Confirm{}), want: []string{"confirm | boat create: asks to confirm always, was on a condition in the app's code"}},
		{name: "another condition in code", was: confirm(commandspec.Confirm{If: OnBoat}), now: confirm(commandspec.Confirm{If: OtherBoat})},
		{name: "a value typed back", was: confirm(commandspec.Confirm{}), now: confirm(commandspec.Confirm{Match: "name"}), want: []string{"confirm | boat create: without a terminal its confirmation needs --confirm with the value of --name, was --yes"}},

		{name: "a format gone", was: func(m *Model) error {
			m.Output.Formats = map[string]*commandspec.Format{"csv": {Kind: commandspec.FormatTable}}
			return nil
		}, want: []string{"format | boat create: no longer prints csv", "format | boat get: no longer prints csv", "format | boat list: no longer prints csv", "format | setting get: no longer prints csv"}},
		{name: "an exit code", now: func(m *Model) error { m.Errors.Exact = map[string]int{"GONE": 5}; m.Errors.HTTP["404"] = 4; return nil }, want: []string{
			"exit | HTTP status 404 exits 4, was 5", "exit | error code GONE exits 5, was not set",
		}},
		{name: "fewer items", now: func(m *Model) error { m.Paging.MaxItems = 50; return nil }, want: []string{"paged | --all stops at 50 items, was 10000"}},
		{name: "a secret answer field", now: func(m *Model) error { m.Secrets.Fields = []string{"Boat.tags"}; return nil }, want: []string{
			"answer | boat create: tags in the answer is secret now and printed as a mask", "answer | boat get: tags in the answer is secret now and printed as a mask",
			"answer | boat list: tags in the answer is secret now and printed as a mask", "answer | setting get: tags in the answer is secret now and printed as a mask",
		}},
		set("a column", "boats", func(_ *Model, c *commandspec.Command) { c.Output.Columns = commandspec.Columns("id", "label") }, "format | boat list: a table no longer has the column TAGS"),
		{name: "a question asked less often", was: confirm(commandspec.Confirm{}), now: confirm(commandspec.Confirm{When: ".force"}), want: []string{keeps + "confirm | boat create: asks to confirm when `.force`, was always"}},
		both(func(m *Model) error {
			m.Field("createBoat").Arg("mode").Bool = &commandspec.BoolMap{True: "MERGE", False: "SKIP"}
			return nil
		}, set("what a switch sends", "createBoat", func(_ *Model, c *commandspec.Command) {
			c.Arg("mode").Bool = &commandspec.BoolMap{True: "REPLACE", False: "SKIP"}
		}, `values | boat create: --mode sends "REPLACE", was "MERGE"`)),
		set("a word", "settings", func(m *Model, c *commandspec.Command) { _ = m.Positional(c, "harborId") }, keeps+"positional | setting get: takes `HARBOR_ID` by position, was none"),
		both(func(m *Model) error { return m.Positional(m.Field("settings"), "harborId") }, set("one more word", "settings", func(m *Model, c *commandspec.Command) { _ = m.Positional(c, "harborId", "limit") }, keeps+"positional | setting get: takes `HARBOR_ID LIMIT` by position, was `HARBOR_ID`")),
		both(func(m *Model) error { return m.Positional(m.Field("settings"), "harborId", "limit") }, set("a word gone", "settings", func(_ *Model, c *commandspec.Command) { c.Arg("limit").Positional = 0 }, "positional | setting get: takes `HARBOR_ID` by position, was `HARBOR_ID LIMIT`")),
		set("another format in a pipe", "boat", func(_ *Model, c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Default: commandspec.FormatTable}
		}, "format | boat get: prints table in a pipe, was json"),
	}
	var kinds []string
	for _, tc := range cases {
		got := changesOf(t, tc)
		for _, l := range got {
			kinds = append(kinds, strings.Fields(strings.TrimPrefix(l, keeps))[0])
		}
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: changes\n  %s\nwant\n  %s", tc.name, strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
		}
	}
	// A new kind needs a case; TestSummaryReportsChangesSinceThePreviousList
	// has these.
	kinds = append(kinds, ChangePositional, ChangePaged, ChangeUnpaged)
	for _, k := range changeKinds {
		if !slices.Contains(kinds, k) {
			t.Errorf("change kind %s has no case", k)
		}
	}
}

// changeAPI is changeSDL with the types a case moves an answer to.
const changeAPI = changeSDL + `
type Crate { id: ID! label: String tags: String @deprecated(reason: "gone") owner: Owner @deprecated(reason: "gone") }
type Tagged { id: ID! label: String tags: [String!] owner: Owner }`

func changesOf(t *testing.T, tc changeCase) []string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "cmdlist")
	opts := func(f func(m *Model) error) []Option {
		o := []Option{Hook(named)}
		if strings.Contains(tc.name, "custom flag") && f == nil {
			o = append(o, Hook(func(m *Model) error {
				m.Commands = append(m.Commands, &commandspec.Command{Name: "sail", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"to": {Type: commandspec.CustomFlagString}}}})
				return nil
			}))
		}
		if f != nil {
			o = append(o, Hook(f))
		}
		return o
	}
	generateInto(t, out, changeAPI, opts(tc.was)...)
	sdl := changeAPI
	if tc.old != "" {
		if !strings.Contains(sdl, tc.old) {
			t.Fatalf("%s: the schema has no %q", tc.name, tc.old)
		}
		sdl = strings.ReplaceAll(sdl, tc.old, tc.cur)
	}
	sum := generateInto(t, out, sdl, opts(tc.now)...)
	var got []string
	for _, c := range sum.Changes {
		if c.Command != "" && !strings.HasPrefix(c.Text, c.Command+": ") {
			t.Errorf("%s: %q does not start with its command %q", tc.name, c.Text, c.Command)
		}
		line := c.Kind + " | " + c.Text
		if !c.Breaks {
			line = keeps + line
		}
		got = append(got, line)
	}
	return got
}

// A list an older version wrote may hold none of what a comparison reads
// (Inputs, Answer, Returns, an argument's Type or Choices): that part says
// nothing, never something false.
func TestChangesOfAnOlderList(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "cmdlist")
	api := strings.Replace(changeAPI, "number: String!", "number: String = \"0\"", 1)
	generateInto(t, out, api, Hook(named))
	file := filepath.Join(out, "commands_gen.go")
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"Type", "Returns", "Answer", "Document", "SelectPlaceholder", "Choices", "Inputs", "Outputs"} {
		old := regexp.MustCompile(`(?m)^\s*`+field+`:\s.*\n`).ReplaceAll(src, nil)
		if string(old) == string(src) && field != "Inputs" {
			t.Fatalf("the list has no %s", field)
		}
		if field == "Inputs" {
			old = regexp.MustCompile(`Inputs:`).ReplaceAll(src, []byte("Inputz:"))
		}
		if field == "Outputs" { // the release that added it added InputField.Default
			old = regexp.MustCompile(`HasDefault: true, Default: "0"`).ReplaceAll(old, []byte("HasDefault: true"))
		}
		if err := os.WriteFile(file, old, 0o600); err != nil {
			t.Fatal(err)
		}
		if sum := generateInto(t, out, api, Hook(named)); len(sum.Changes) != 0 || slices.ContainsFunc(sum.Notes, func(n string) bool { return strings.Contains(n, "not compared") }) {
			t.Errorf("a list without %s: %s%q", field, changeLines(sum.Changes), sum.Notes)
		}
	}
}

// hooks runs hooks in order; a nil one is none.
func hooks(fs ...func(m *Model) error) func(m *Model) error {
	return func(m *Model) error {
		for _, f := range fs {
			if f != nil {
				if err := f(m); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
