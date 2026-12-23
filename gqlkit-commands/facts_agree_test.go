package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// factCase is a query with one input under test: an argument, or a value
// that fills one. Its command is the list command of a group of its own,
// so each is walked as the command and as the bare group.
type factCase struct {
	name, field string
	args        string // the field's arguments in SDL
	hook        func(m *commandgen.Model, c *commandspec.Command) error
	flag, short string
	required    bool
	orFlag      string   // the flag that stands in for the value
	def         string   // the default, as text
	lookup      bool     // looked up when left out
	kind        string   // the word help names the flag's value with ("" for a switch)
	choices     []string // values taken
	completed   bool     // the choices are offered by completion
	repeats     bool
}

// factPlace is what one place says of the flag.
type factPlace struct {
	required, lookup bool
	short            string
	def              string
	orFlag           bool
	choices          []string
	doc              bool
	repeats          bool
}

const factDoc = "Only `archived` ones"

// factCases are the kinds of an argument × what may be said of it, then a
// value × how a run without its flag gets it × what it fills.
func factCases() []factCase {
	var out []factCase
	add := func(tc factCase) {
		tc.field = fmt.Sprintf("f%dThings", len(out))
		out = append(out, tc)
	}
	for _, k := range []struct{ typ, def, text, kind string }{
		{"String", `"dog"`, "dog", "string"}, {"ID", `"d1"`, "d1", "string"}, {"Int", "25", "25", "int"}, {"Float", "2.5", "2.5", "float"},
		{"Boolean", "true", "true", ""}, {"Level", "LOW", "LOW", "string"}, {"Date", `"2026-01-02"`, "2026-01-02", "string"}, {"JSON", `"j"`, "j", "string"},
		{"[String!]", `["x"]`, "x", "stringArray"}, {"[Level!]", "[LOW]", "LOW", "stringArray"},
		{"[[Level!]!]", "", "", "stringArray"}, {"[[Int!]!]", "", "", "stringArray"}, {"Filter", "", "", "string"},
	} {
		for _, null := range []string{"optional", "required", "default"} {
			if null == "default" && k.def == "" {
				continue
			}
			for _, short := range []string{"", "s"} {
				tc := factCase{name: k.typ + " " + null + " " + short, flag: "val", short: short, required: null == "required", kind: k.kind, repeats: strings.HasPrefix(k.typ, "[")}
				tc.args = `"` + factDoc + `" val: ` + k.typ
				switch null {
				case "required":
					tc.args += "!"
				case "default":
					tc.args += " = " + k.def
					tc.def = k.text
				}
				if strings.Contains(k.typ, "Level") {
					tc.choices, tc.completed = []string{"LOW", "HIGH"}, !strings.HasPrefix(k.typ, "[[")
				}
				if k.typ == "Filter" {
					tc.flag = "val-json"
				}
				tc.hook = func(_ *commandgen.Model, c *commandspec.Command) error {
					a := c.Arg("val")
					if a == nil {
						a = c.Whole("val")
					}
					a.Short = tc.short
					return nil
				}
				add(tc)
			}
		}
	}
	for _, from := range []string{"default", "lookup", "nothing"} {
		for _, null := range []string{"required", "optional"} {
			for _, own := range []bool{false, true} {
				for _, short := range []string{"", "s"} {
					n := len(out)
					tc := factCase{
						name: fmt.Sprintf("value %s %s own flag=%v %s", from, null, own, short), flag: fmt.Sprintf("team-%d", n), short: short, kind: "string",
						args: "v: ID" + map[string]string{"required": "!"}[null], lookup: from == "lookup", required: from == "nothing" && null == "required",
					}
					if from == "default" {
						tc.def = "web"
					}
					if own && tc.required {
						tc.orFlag = "v"
					}
					tc.hook = func(m *commandgen.Model, c *commandspec.Command) error {
						v := &commandspec.Value{Flag: commandspec.Ptr(tc.flag), Short: short, Doc: factDoc}
						name := fmt.Sprintf("team%d", n)
						switch from {
						case "default":
							v.Default = commandspec.Ptr("web")
						case "lookup":
							v.Fallback = &commandspec.Fallback{Query: "query { me }", Pick: ".me"}
						}
						m.Values[name] = v
						if own {
							c.Arg("v").Source = &commandspec.ArgSource{Value: name}
							c.Values = append(c.Values, name)
							return nil
						}
						return m.Fill(c, "v", name)
					}
					add(tc)
				}
			}
		}
	}
	return out
}

// factsOfText reads a flag's line of help or llms.txt.
func factsOfText(line, flag string) factPlace {
	p := factPlace{
		required: strings.Contains(line, "required"), lookup: strings.Contains(line, "looked up when left out"),
		orFlag: strings.Contains(line, "the flag of what it fills"), doc: strings.Contains(line, "archived"),
		repeats: strings.Contains(line, "stringArray") || strings.Contains(line, "repeatable") || strings.Contains(line, "list of "),
	}
	for _, s := range []string{"-s, --" + flag, "`--" + flag + "` (-s)", "(-s)"} {
		if strings.Contains(line, s) {
			p.short = "s"
		}
	}
	if _, rest, ok := strings.Cut(line, "default "); ok {
		p.def = strings.Trim(strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(",;:) \n", r) })[0], `"[]`)
	}
	if _, rest, ok := strings.Cut(line, "one of "); ok {
		p.choices = strings.Split(strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(",;:) \n", r) })[0], "|")
	}
	return p
}

// factsOfDescribe reads a flag's object of describe --json, an argument's
// or a value's.
func factsOfDescribe(t *testing.T, out, flag string) factPlace {
	t.Helper()
	type object struct {
		Flag, Short, Doc string
		Required, List   bool
		Fallback         bool
		OrFlags          []string
		Default          any
		ArgDefault       any
		Choices          []string
		Items            struct{ Choices []string }
	}
	var d struct {
		Command struct{ Flags, Values []object }
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, o := range append(d.Command.Flags, d.Command.Values...) {
		if o.Flag != flag {
			continue
		}
		p := factPlace{required: o.Required, lookup: o.Fallback, orFlag: o.OrFlags != nil, short: o.Short, doc: strings.Contains(o.Doc, "archived"), choices: o.Choices, repeats: o.List}
		if o.Items.Choices != nil {
			p.choices = o.Items.Choices
		}
		def := o.Default
		if def == nil {
			def = o.ArgDefault
		}
		if l, ok := def.([]any); ok && len(l) == 1 {
			def = l[0]
		}
		if def != nil {
			p.def = fmt.Sprint(def)
		}
		return p
	}
	return factPlace{}
}

// TestFactsAgreeEverywhere (blind test 7, I19, I21, I25, I27): whatever
// one of help, describe and llms.txt says of a flag (that it is needed,
// its default, that it is looked up, the values it takes, its short form,
// its description, that it repeats) the others say too, and completion
// offers the values; for every kind of argument and of value, on the
// command and on the bare group that runs it. Help names a flag's value
// by its kind, never by a word of the description.
//
// The older guards compared which flags the places name, and followed an
// argument's description; none read a value's facts or a list of lists'.
func TestFactsAgreeEverywhere(t *testing.T) {
	t.Parallel()
	cases := factCases()
	var sdl strings.Builder
	sdl.WriteString("scalar Date\nscalar JSON\nenum Level { LOW HIGH }\ninput Filter { a: Int! }\ntype Query {\n  me: ID\n")
	for _, tc := range cases {
		fmt.Fprintf(&sdl, "  %s(%s): [String!]\n", tc.field, tc.args)
	}
	sdl.WriteString("}\n")
	list := genListWith(t, sdl.String(), commandgen.Config{
		Scalars:      map[string]string{"Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON},
		InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(0)},
		Naming:       commandgen.Naming{Command: func(op *commandgen.Operation) string { return strings.ToLower(op.Name) + " list" }},
	}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, tc := range cases {
			if err := tc.hook(m, m.Field(tc.field)); err != nil {
				return fmt.Errorf("%s: %w", tc.name, err)
			}
		}
		return nil
	}))
	e := newEnv(t, list)
	page := e.run("", "describe", "--llms").stdout
	for _, tc := range cases {
		group := strings.ToLower(tc.field)
		want := factPlace{required: tc.required, lookup: tc.lookup, short: tc.short, def: tc.def, orFlag: tc.orFlag != "", choices: tc.choices, doc: true, repeats: tc.repeats}
		check := func(where string, got factPlace) {
			t.Helper()
			if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
				t.Errorf("%s: %s says\n  %+v, want\n  %+v", tc.name, where, got, want)
			}
		}
		for _, path := range [][]string{{group, "list"}, {group}} {
			help := e.run("", append(slices.Clone(path), "--help")...).stdout
			line := lineWith(help, "--"+tc.flag+" ")
			if line == "" {
				t.Errorf("%s: %v --help has no --%s:\n%s", tc.name, path, tc.flag, help)
				continue
			}
			check(strings.Join(path, " ")+" --help", factsOfText(line, tc.flag))
			if word := strings.Fields(line[strings.Index(line, "--"+tc.flag+" ")+len(tc.flag)+2:])[0]; tc.kind != "" && word != tc.kind || tc.kind == "" && word != "Only" {
				t.Errorf("%s: help names the value %q, want %q: %s", tc.name, word, tc.kind, line)
			}
			check("describe --json "+strings.Join(path, " "), factsOfDescribe(t, e.run("", append([]string{"describe", "--json"}, path...)...).stdout, tc.flag))
			if tc.completed {
				got := strings.Fields(e.run("", append(append([]string{"__complete"}, path...), "--"+tc.flag+"=")...).stdout)
				for _, c := range tc.choices {
					if !slices.Contains(got, c) {
						t.Errorf("%s: %v: completion offers %v, want %s", tc.name, path, got, c)
					}
				}
			}
		}
		line := lineWith(llmsSection(page, "acme", group+" list"), "--"+tc.flag+"`")
		if strings.HasPrefix(tc.name, "value") {
			// The values section holds what is said once for every command.
			line += "\n" + lineWith(page, "(--"+tc.flag)
		}
		check("llms.txt", factsOfText(line, tc.flag))
	}
}

// TestGroupDescribesItsRun (blind test 7, I27): a bare group that runs a
// command is described with everything the command's own description says
// of a run; only what names the command, its words among them, is its own.
func TestGroupDescribesItsRun(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type W { id: ID! name: String } type P { nodes: [W!]! next: String }
type Query { widgets(teamId: ID!, first: Int, after: String, tag: String): P! }`,
		commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			c := m.Field("widgets")
			c.Confirm = &commandspec.Confirm{Message: "List?"}
			c.Output = &commandspec.CommandOutput{FormatFlag: "as"}
			m.Values["team"] = &commandspec.Value{Doc: "team"}
			if err := m.Fill(c, "teamId", "team"); err != nil {
				return err
			}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".nodes"})
		}))
	e := newEnv(t, list)
	describe := func(path ...string) map[string]json.RawMessage {
		var d struct{ Command map[string]json.RawMessage }
		r := e.run("", append([]string{"describe", "--json"}, path...)...)
		if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
			t.Fatalf("%v: %v %s", path, err, r.stderr)
		}
		return d.Command
	}
	cmd, group := describe("widget", "list"), describe("widget")
	own := []string{"name", "kind", "operation", "summary", "doc", "aliases", "examples"}
	for _, key := range []string{"flags", "runnerFlags", "values", "confirm", "output", "paging", "returns"} {
		if cmd[key] == nil {
			t.Errorf("the command's description has no %s", key)
		}
	}
	for key, want := range cmd {
		if got := group[key]; !slices.Contains(own, key) && string(got) != string(want) {
			t.Errorf("%s of the group is %s, of the command %s", key, got, want)
		}
	}
	// api graphql is no command of the list, and prints as one.
	if api := describe("api", "graphql"); !strings.Contains(string(api["output"]), `"yaml"`) {
		t.Errorf("api graphql: output %s, want its formats", api["output"])
	}
}
