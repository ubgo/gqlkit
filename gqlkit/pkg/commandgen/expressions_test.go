package commandgen

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const exprSDL = `
type W { id: ID! name: String! }
type WPage { items: [W!]! next: String more: Boolean total: Int }
type Query { ws(cursor: String, page: Int): WPage! w(id: ID!): W }
type Mutation { dropW(id: ID!): Boolean! }
`

// exprCase sets one setting of the list to a text: a jq path, a template
// or a command glob. want is in the error when the text is bad.
type exprCase struct {
	name      string
	set       func(m *Model, text string) error
	good, bad string
	want      string
}

// paged pages ws as a cursor list with the parts given, the rest valid.
func paged(m *Model, p commandspec.PagingSpec) error {
	p.Style, p.Limit, p.Cursor = commandspec.PagingCursor, "", "cursor"
	p.Next = orText(p.Next, ".next")
	p.Items = orText(p.Items, ".items")
	return m.Page(m.Field("ws"), p)
}

func orText(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// listFormat sets the list's format x.
func listFormat(f commandspec.Format) func(m *Model, text string) error {
	return func(m *Model, _ string) error {
		m.Output.Formats = map[string]*commandspec.Format{"x": &f}
		return nil
	}
}

// exprCases are every jq path, template and command glob of a list, each
// with a text that works and one that does not.
func exprCases() []exprCase {
	const badJQ = ".id ==="
	return []exprCase{
		{"format Path", func(m *Model, s string) error {
			return listFormat(commandspec.Format{Kind: commandspec.FormatLines, Path: s})(m, s)
		}, ".id", badJQ, "format x: Path"},
		{"format From", func(m *Model, s string) error {
			return listFormat(commandspec.Format{Kind: commandspec.FormatLines, Path: ".id", From: s})(m, s)
		}, ".items", badJQ, "format x: From"},
		{"format Key", func(m *Model, s string) error {
			return listFormat(commandspec.Format{Kind: commandspec.FormatKeyValue, Key: s, Value: "id"})(m, s)
		}, ".name", ".name ===", "format x"},
		{"format Value", func(m *Model, s string) error {
			return listFormat(commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "name", Value: s})(m, s)
		}, ".id", ".id ===", "format x"},
		{"format column", func(m *Model, s string) error {
			return listFormat(commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "A", Path: s}}})(m, s)
		}, ".id", badJQ, "format x: column A"},
		{"format template Text", func(m *Model, s string) error {
			return listFormat(commandspec.Format{Kind: commandspec.FormatTemplate, Text: s})(m, s)
		}, "{{.id}}", "{{.id", "format x: Text"},
		{"Errors.CodePath", func(m *Model, s string) error { m.Errors.CodePath = s; return nil }, ".extensions.code", badJQ, "Errors.CodePath"},
		{"value Fallback.Pick", func(m *Model, s string) error {
			m.Values = map[string]*commandspec.Value{"wid": {Flag: commandspec.Ptr("wid"), Fallback: &commandspec.Fallback{Query: `query { w(id: "1") { id } }`, Pick: s}}}
			return nil
		}, ".w.id", "$nosuch", "value wid: Fallback.Pick"},
		{"resolver Pick", func(m *Model, s string) error {
			m.Values = map[string]*commandspec.Value{"wname": {Flag: commandspec.Ptr("wname")}}
			m.Arguments = map[string]*commandspec.ListBinding{"id": {Resolve: &commandspec.Resolve{Uses: []string{"wname"}, Query: `query($wname: ID!) { w(id: $wname) { id } }`, Pick: s}}}
			return nil
		}, ".w.id | select($wname != null)", ".w.id | $other", "resolver id: Pick"},
		{"Output.Columns", func(m *Model, s string) error {
			m.Field("w").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "A", Path: s}}}
			return nil
		}, ".name", badJQ, "Output: column A"},
		{"Output.From", func(m *Model, s string) error {
			m.Field("ws").Output = &commandspec.CommandOutput{From: s}
			return nil
		}, ".items", badJQ, "Output.From"},
		{"Output.Define", func(m *Model, s string) error {
			m.Field("w").Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"y": {Kind: commandspec.FormatLines, Path: s}}}
			return nil
		}, ".id", badJQ, "format y: Path"},
		{"Confirm.When", func(m *Model, s string) error {
			m.Field("dropW").Confirm = &commandspec.Confirm{When: s}
			return nil
		}, ".id != null", badJQ, "Confirm.When"},
		{"Paging.Items", func(m *Model, s string) error { return paged(m, commandspec.PagingSpec{Items: s}) }, ".items", badJQ, "Paging.Items"},
		{"Paging.Next", func(m *Model, s string) error { return paged(m, commandspec.PagingSpec{Next: s}) }, ".next", badJQ, "Paging.Next"},
		{"Paging.HasNext", func(m *Model, s string) error { return paged(m, commandspec.PagingSpec{HasNext: s}) }, ".more", badJQ, "Paging.HasNext"},
		{"Paging.TotalPages", func(m *Model, s string) error {
			return m.Page(m.Field("ws"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Items: ".items", TotalPages: s})
		}, ".total", badJQ, "Paging.TotalPages"},
		{"Hooks.Before glob", func(m *Model, s string) error {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{s}}}
			return nil
		}, "w *", "nosuch *", `Hooks.Before hook audit: glob "nosuch *" matches no command`},
		{"Hooks.After glob", func(m *Model, s string) error {
			m.Hooks.After = []commandspec.HookRef{{Hook: "audit", Commands: []string{s}}}
			return nil
		}, "drop-w", "drop", `Hooks.After hook audit: glob "drop" matches no command`},
		{"Hooks exclusion glob", func(m *Model, s string) error {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{s}}}
			return nil
		}, "!w get", "!w gte", `glob "!w gte" matches no command`},
		{"Hooks glob that is no glob", func(m *Model, s string) error {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{s}}}
			return nil
		}, "w [gl]*", "w [gl", "is not a glob"},
		{"Hooks with no glob", func(m *Model, s string) error {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: strings.Fields(s)}}
			return nil
		}, "*", "", "no command glob"},
		{"ListVerb", func(m *Model, s string) error { m.ListVerb = s; return nil }, "get", "ls", `ListVerb "ls"`},
	}
}

// Every jq path, template and command glob a list holds fails generation
// when it does not parse (or names a $variable it cannot see) or matches
// no command, naming where it is set; the same text that works passes.
// The cases cover every place commandspec.Expressions reads (a new one
// without a case fails here). Blind test 3 (D10, D20): an invalid
// Confirm.When, and a ListVerb or hook glob that matched nothing, passed
// generation; the command then failed on every run, or the hook never ran.
func TestEveryExpressionAndGlobFailsGenerationWhenBroken(t *testing.T) {
	t.Parallel()
	cases := exprCases()
	for _, tc := range cases {
		for _, bad := range []bool{false, true} {
			text := tc.good
			if bad {
				text = tc.bad
			}
			_, err := gen(t, exprSDL, Hook(named), Hook(func(m *Model) error { return tc.set(m, text) }))
			switch {
			case !bad && err != nil:
				t.Errorf("%s: %q fails: %v", tc.name, text, err)
			case bad && err == nil:
				t.Errorf("%s: %q passes generation", tc.name, text)
			case bad && !strings.Contains(err.Error(), tc.want):
				t.Errorf("%s: %q: error %q does not say %q", tc.name, text, err, tc.want)
			}
		}
	}
	// Each place Expressions names (its literal where-texts) has a case.
	src, err := os.ReadFile("../commandspec/expressions.go")
	if err != nil {
		t.Fatal(err)
	}
	places := regexp.MustCompile(`add\([^,"]*"([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(places) < 10 {
		t.Fatalf("found %d places in expressions.go", len(places))
	}
	for _, p := range places {
		covered := false
		for _, tc := range cases {
			if strings.Contains(tc.want, strings.TrimSpace(strings.Trim(p[1], ": "))) {
				covered = true
			}
		}
		if !covered {
			t.Errorf("Expressions reads %q, which no case breaks", p[1])
		}
	}
}

// A field name written without its dot (From: "choices") is a jq function
// call that does not exist; generation fails at every jq place and the
// error says which field path was meant. An app replayed after blind
// test 3: a command's Output.From "choices" made every -o table run exit
// 12; the D10 check then failed generation with "function not defined:
// choices/0" and no pointer to the fix.
func TestBareFieldNameNamesTheDottedPath(t *testing.T) {
	t.Parallel()
	n := 0
	for _, tc := range exprCases() {
		if strings.Contains(tc.name, "glob") || strings.Contains(tc.name, "template") || strings.Contains(tc.name, "Key") || strings.Contains(tc.name, "Value") || tc.name == "ListVerb" {
			continue // not jq, or a field name on purpose
		}
		n++
		for _, word := range []string{"items", "next_page", "itemsList"} {
			_, err := gen(t, exprSDL, Hook(named), Hook(func(m *Model) error { return tc.set(m, word) }))
			if err == nil {
				t.Errorf("%s: %q passes generation", tc.name, word)
				continue
			}
			if !strings.Contains(err.Error(), `field is "`+"."+word+`"`) {
				t.Errorf("%s: %q: error %q does not name .%s", tc.name, word, err, word)
			}
		}
	}
	if n < 12 {
		t.Fatalf("only %d jq places walked", n)
	}
	// A real jq function stays a function: no hint, and it passes.
	if _, err := gen(t, exprSDL, Hook(named), Hook(func(m *Model) error {
		m.Field("ws").Output = &commandspec.CommandOutput{From: "[.items[]] | reverse"}
		return nil
	})); err != nil {
		t.Errorf("a jq function call fails: %v", err)
	}
}
