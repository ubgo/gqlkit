package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const outputSDL = `
enum State { OPEN CLOSED }
scalar JSON
interface Named { title: String! }
type Owner implements Named { title: String! email: String }
type W implements Named { id: ID! title: String! label: String @deprecated(reason: "use title") state: State owner: Owner tags: [String!] meta: JSON }
type WEdge { cursor: String node: W }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type WConn { edges: [WEdge!]! pageInfo: PageInfo! totalCount: Int }
type Box { size: Int! items: [W!]! }
type Query {
  ws: [W!]!
  w(id: ID!): W
  conn(first: Int, after: String): WConn!
  box: Box
  words: [String!]!
  grid: [[W!]!]!
  named: [Named!]!
}
type Mutation { ping: Boolean }`

// outputPlace is a setting that reads the answer: how it is set to a path.
type outputPlace struct {
	name string // as the error names it
	set  func(o *commandspec.CommandOutput, path string)
}

func define(f func(path string) *commandspec.Format) func(o *commandspec.CommandOutput, path string) {
	return func(o *commandspec.CommandOutput, path string) {
		o.Define = map[string]*commandspec.Format{"x": f(path)}
	}
}

// outputPlaces are the settings of one command that read a field of its
// rows.
var outputPlaces = []outputPlace{
	{"Output: column A", func(o *commandspec.CommandOutput, p string) { o.Columns = []commandspec.Column{{Title: "A", Path: p}} }},
	{"format x: column A", define(func(p string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "A", Path: p}}}
	})},
	{"format x: Path", define(func(p string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatLines, Path: p}
	})},
	{"format x: Key", define(func(p string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: p, Value: ".id", Style: commandspec.KVPlain}
	})},
	{"format x: Value", define(func(p string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "id", Value: p}
	})},
	{"format x: Value", define(func(p string) *commandspec.Format {
		if !strings.ContainsAny(p, "[= ") {
			p = strings.TrimPrefix(p, ".") // a field may be named without its dot
		}
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "id", Value: p}
	})},
}

// Blind test 6 (H4): a table column the answer does not have printed blank
// under its title with exit 0 (after a schema rename, on every default
// table), and a From, Path, Key or Value naming no field failed at every
// run. Each is checked against the document's selection: every setting that
// reads the rows × every shape of answer × a field that is there, one that
// is not, and one only a run can tell.
func TestOutputSettingsReadTheSelection(t *testing.T) {
	t.Parallel()
	bad := map[string]string{
		".zork":        `the document does not select "zork"; it has `,
		".label":       `the document does not select "label"; it has `, // deprecated: not in the default selection
		".owner.zork":  `"zork"; it has `,
		".title.zork":  `.title is text (String!), so it has no "zork"`,
		".tags.zork":   `.tags is a list ([String!]), so it has no "zork"`,
		`.state=="NO"`: `State has no value "NO"`,
		// J69 of blind test 8: jq that fails over every value of the type.
		`.title | todate`:         `.title is text (String!), which todate does not take`,
		`.owner.email | @sh | -.`: `text, which cannot be negated`,
		`.state | keys`:           `.state is text (State), which keys does not take`,
		`.title | test("(")`:      `the pattern of test is not a regular expression: missing closing )`,
	}
	good := []string{".title", ".owner.email", ".tags", ".tags[0]", ".meta.any.thing", `.["ti" + "tle"]`, ".zork // .title", ".state == \"OPEN\"",
		`.state | has("a")`, ".owner | length", ".title | fromdate", ".tags | join(\",\")", ".meta | todate", ".id | tonumber"}
	for _, field := range []string{"ws", "w", "conn", "conn paged", "box"} {
		for _, p := range outputPlaces {
			run := func(path string) error {
				_, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error {
					name, isPaged := strings.CutSuffix(field, " paged")
					c := m.Field(name)
					if isPaged {
						if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay}); err != nil {
							return err
						}
					}
					if field == "conn" {
						if err := m.Select(c, "edges { node { id title state owner { title email } tags meta } }"); err != nil {
							return err
						}
					}
					o := &commandspec.CommandOutput{}
					p.set(o, path)
					if name == "box" || name == "conn" && !isPaged {
						// The rows are inside the answer.
						from := map[string]string{"box": ".items", "conn": "[.edges[].node]"}[name]
						o.From = from
						for _, f := range o.Define {
							o.From = ""
							if f.Kind == commandspec.FormatLines {
								f.Path = from + "[]" + path
								if name == "conn" {
									f.Path = from + "[0]" + path
								}
							} else {
								f.From = from
							}
						}
					}
					c.Output = o
					return nil
				}))
				return err
			}
			for _, path := range good {
				if strings.ContainsAny(path, "[/= ") && !strings.HasPrefix(path, ".") || strings.Contains(p.name, "Path") && strings.Contains(path, " ") && (field == "box" || field == "conn") {
					continue // the prefix above makes another expression of it
				}
				if err := run(path); err != nil {
					t.Errorf("%s: %s %s: refused: %v", field, p.name, path, err)
				}
			}
			for path, want := range bad {
				err := run(path)
				switch {
				case err == nil:
					t.Errorf("%s: %s %s: passes generation", field, p.name, path)
				case !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), p.name):
					t.Errorf("%s: %s %s: error %q does not say %q", field, p.name, path, err, want)
				}
			}
		}
	}
}

// The path to the rows (From), a template's fields and a lines Path over
// an answer that is not a list of objects.
func TestOutputSourcesReadTheSelection(t *testing.T) {
	t.Parallel()
	text := func(s string) *commandspec.CommandOutput {
		return &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"x": {Kind: commandspec.FormatTemplate, Text: s}}}
	}
	from := func(s string) *commandspec.CommandOutput { return &commandspec.CommandOutput{From: s} }
	define := func(f commandspec.Format) *commandspec.CommandOutput {
		return &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"x": &f}}
	}
	for _, tc := range []struct {
		field, want string
		out         *commandspec.CommandOutput
	}{
		{"box", "", from(".items")},
		{"box", "", from("[.items[] | select(.state == \"OPEN\")]")},
		{"box", `Output.From .nodes: the document does not select "nodes"; it has items, size`, from(".nodes")},
		{"box", "", from(".size")}, // a table of one value
		{"box", "format x: From .nodes", define(commandspec.Format{Kind: commandspec.FormatTable, From: ".nodes"})},
		{"box", "format x: From .nodes", define(commandspec.Format{Kind: commandspec.FormatKeyValue, From: ".nodes", Key: "id", Value: "id"})},
		// A path over an answer that is the list already reads the list.
		{"ws", "", from(".items")},
		{"words", "", define(commandspec.Format{Kind: commandspec.FormatLines, Path: "."})},
		{"words", `.[] is text (String!), so it has no "id"`, define(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id"})},
		{"grid", `.[] is a list ([W!]!), so it has no "id"`, define(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id"})},
		{"ws", `.id is an ID (ID!), so it has no "zork"`, define(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id.zork"})},
		{"ws", `.id is an ID (ID!), so it has no items`, define(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id[]"})},
		{"w", "", define(commandspec.Format{Kind: commandspec.FormatGo, Columns: commandspec.Columns("title", ".tags[]", ".owner.email")})},
		{"ws", "", define(commandspec.Format{Kind: commandspec.FormatGo, Columns: commandspec.Columns("title")})},
		{"ws", `"zork"`, define(commandspec.Format{Kind: commandspec.FormatGo, Columns: commandspec.Columns("title", "zork")})},
		{"words", `so it has no "id"`, define(commandspec.Format{Kind: commandspec.FormatGo, Columns: commandspec.Columns("id")})},
		{"ws", "not a Func", define(commandspec.Format{Kind: commandspec.FormatGo, Columns: []commandspec.Column{commandspec.ColumnFromFunc("X", MarkBoat)}})},
		{"named", "", define(commandspec.Format{Kind: commandspec.FormatLines, Path: ".__typename"})},
		{"w", "", text("{{.id}} {{.owner.email}} {{with .owner}}{{.email}}{{end}} {{range .tags}}{{.}}{{end}} {{$.title}}{{if .meta.x}}y{{end}}")},
		{"ws", "", text("{{range .}}{{.id}}{{else}}none{{end}}{{range $i, $w := .}}{{$i}}{{$w.id}}{{end}}")},
		{"box", "", text("{{range .items}}{{.id}}{{end}}{{.size}}")},
		{"w", `format x: Text: the document does not select "zork"`, text("{{.zork}}")},
		{"w", `"zork"`, text("{{.owner.zork}}")},
		{"w", `"zork"`, text("{{with .owner}}{{.zork}}{{end}}")},
		{"w", `"zork"`, text("{{if .zork}}y{{end}}")},
		{"w", `"zork"`, text("{{printf \"%s\" .zork}}")},
		{"w", `"zork"`, text("{{with .owner}}{{$.zork}}{{end}}")},
		{"ws", ". is a list", text("{{.id}}")},
		{"box", "it ranges over the answer, which is one object", text("{{range .}}{{.}}{{end}}")},
		{"ws", `"zork"`, text("{{range .}}{{.zork}}{{end}}")},
		{"box", `"zork"`, text("{{range .items}}{{.zork}}{{end}}")},
		{"w", `.title is text (String!), so it has no items`, text("{{range .title}}{{.}}{{end}}")},
	} {
		_, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error { m.Field(tc.field).Output = tc.out; return nil }))
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s %+v: refused: %v", tc.field, tc.out, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: want %q, got %v", tc.field, tc.want, err)
		}
	}
}

// Who else may change what is printed: an after hook may add the field and
// a wrapper may return another answer, so generation passes with a note; a
// replaced command prints what its handler gives, so nothing is checked.
func TestOutputSettingsOfAChangedAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		set        func(m *Model, c *commandspec.Command)
		fails, say bool
	}{
		{"plain", func(*Model, *commandspec.Command) {}, true, false},
		{"after hook", func(m *Model, _ *commandspec.Command) {
			m.Hooks.After = []commandspec.HookRef{{Hook: "h", Commands: []string{"ws *"}}}
		}, false, true},
		{"after hook elsewhere", func(m *Model, _ *commandspec.Command) {
			m.Hooks.After = []commandspec.HookRef{{Hook: "h", Commands: []string{"*", "!ws *"}}}
		}, true, false},
		{"before hook", func(m *Model, _ *commandspec.Command) {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "h", Commands: []string{"*"}}}
		}, true, false},
		{"wrap", func(_ *Model, c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		}, false, true},
		{"replace", func(_ *Model, c *commandspec.Command) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		}, false, false},
	} {
		res, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error {
			c := m.Field("ws")
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "zork")}
			tc.set(m, c)
			return nil
		}))
		if (err != nil) != tc.fails {
			t.Errorf("%s: err = %v, want a failure: %v", tc.name, err, tc.fails)
			continue
		}
		if err == nil {
			if said := strings.Contains(strings.Join(res.Summary.Notes, "\n"), "column ZORK .zork"); said != tc.say {
				t.Errorf("%s: noted %v, want %v: %q", tc.name, said, tc.say, res.Summary.Notes)
			}
		}
	}
}

// A format of the whole list (Output.Formats) serves many commands, so it
// is refused only when no command's answer can ever hold what it reads:
// not even with --select, or through api graphql.
func TestListFormatsReadSomeAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path string
		want string
		raw  bool
	}{
		{".owner.email", "", false},
		{".label", "", false},     // --select can ask for it
		{".totalCount", "", true}, // a field of one answer
		{".zork", `format x: Path .zork: no command's answer has it`, false},
		{".owner.zork", `no command's answer has it`, false},
		{".zork", `no command's answer has it`, true},
		{".w.title", "", true}, // api graphql prints the data object
		{".w.title", `no command's answer has it`, false},
		{".wait // .title", "", false},
	} {
		_, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error {
			m.Agents.RawAPI = commandspec.Ptr(tc.raw)
			m.Output.Formats = map[string]*commandspec.Format{"x": {Kind: commandspec.FormatLines, Path: tc.path}}
			return nil
		}))
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: refused: %v", tc.path, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: want %q, got %v", tc.path, tc.want, err)
		}
	}
	// A custom command prints what its handler gives, so any path may fit.
	if _, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error {
		m.Output.Formats = map[string]*commandspec.Format{"x": {Kind: commandspec.FormatLines, Path: ".zork"}}
		m.Add(&commandspec.Command{Name: "stats", Kind: commandspec.KindCustom, Summary: "Stats", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	})); err != nil {
		t.Errorf("with a custom command: %v", err)
	}
}

// The columns the generator chose follow a document a hook wrote: one it
// does not select is dropped, not refused, since nobody asked for it.
func TestDefaultColumnsFollowAHooksDocument(t *testing.T) {
	t.Parallel()
	res, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error {
		c := m.Field("ws")
		c.SelectPlaceholder = "id state"
		c.Document = "query { ws { id state } }"
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, c := range res.Model.Field("ws").Output.Columns {
		titles = append(titles, c.Title)
	}
	if !slices.Equal(titles, []string{"ID", "STATE"}) {
		t.Errorf("columns = %v", titles)
	}
}

// A field that a fragment on another type or a directive may leave out is
// null there, whatever its type says: jq that takes a null is no mistake.
func TestAFieldLeftOutMayBeNull(t *testing.T) {
	t.Parallel()
	for sel, refused := range map[string]bool{
		"title": true, "... on Named { title }": true, "... { title }": true,
		"... on W { title }": false, "title @include(if: true)": false, "... @skip(if: false) { title }": false, "title ... on W { title }": true,
	} {
		_, err := gen(t, outputSDL, Hook(named), Hook(func(m *Model) error {
			c := m.Field("named")
			c.Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"x": {Kind: commandspec.FormatLines, Path: `.title | has("a")`}}}
			return m.Select(c, "__typename "+sel)
		}))
		if (err != nil) != refused || err != nil && !strings.Contains(err.Error(), "which has does not take") {
			t.Errorf("%s: %v, want refused %v", sel, err, refused)
		}
	}
}
