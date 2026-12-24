package commandgen

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// llmsSDL has a description in every place a schema takes one; %[1]s is it.
const llmsSDL = `
%[1]s
enum Size { %[1]s SMALL %[1]s LARGE }
%[1]s
scalar Stamp
%[1]s
input In {
  %[1]s
  name: String!
  %[1]s
  size: Size = SMALL
  %[1]s
  tags: [String!]
}
%[1]s
type Item { %[1]s id: ID! %[1]s at: Stamp }
%[1]s
type Page { %[1]s items: [Item!]! %[1]s next: ID }
type Query {
  %[1]s
  items(%[1]s limit: Int, %[1]s cursor: ID, %[1]s size: Size, %[1]s at: Stamp): Page!
}
type Mutation {
  %[1]s
  itemSave(%[1]s in: In!, %[1]s id: ID!, %[1]s token: String!, %[1]s old: Boolean): Item @deprecated(reason: %[1]s)
}`

// startsPart is a line that Markdown, or a tool that looks for lines, reads
// as the start of something.
var startsPart = regexp.MustCompile("^(?: {0,3}(?:#|=+$|[-*_]{3}|```|~~~|<|\\||\\[.*\\]:|[-+*] |\\d+[.)] )|\t| {4})")

// TestNoTextChangesTheAgentPage (class guard, blind test 8, J39): a
// description of several lines went into llms.txt as it was, so a heading in
// it became a section (a command that does not exist) and an unclosed fence
// took the rest of the page. Every place a schema or a hook gives a text ×
// every kind of Markdown: the lines that start a part of the page are those
// of a page whose texts are one plain word, and the text is all there.
func TestNoTextChangesTheAgentPage(t *testing.T) {
	t.Parallel()
	page := func(text string) string {
		quoted := `"""` + "\n" + text + "\n" + `"""`
		out, err := gen(t, fmt.Sprintf(llmsSDL, quoted), Hook(func(m *Model) error {
			m.App.Name, m.App.Summary = "acme", text
			save := m.Field("itemSave")
			save.Arg("token").Secret = true
			save.Examples = []string{"acme item save\n" + text}
			m.Commands = append(m.Commands, &commandspec.Command{
				Name: "run it", Kind: commandspec.KindCustom, Summary: text, Doc: text + "\n\nMore.",
				Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"n": {Type: commandspec.CustomFlagString, Doc: text}}},
			})
			m.Values = map[string]*commandspec.Value{"team": {Flag: commandspec.Ptr("team"), Doc: text}}
			m.GroupSummaries = map[string]string{"run": text, "item": text}
			return m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"})
		}))
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		return string(out.Files["llms.txt"])
	}
	parts := func(page string) (out []string) {
		fence := ""
		for _, l := range strings.Split(page, "\n") {
			run := l[:len(l)-len(strings.TrimLeft(l, "`"))]
			switch {
			case fence != "":
				if l == fence {
					fence = ""
				}
				continue // an example's own lines
			case len(run) >= 3:
				fence = run
				out = append(out, "a fence")
			case startsPart.MatchString(l):
				first, _, _ := strings.Cut(strings.TrimSpace(l), ":")
				out = append(out, first)
			}
		}
		if fence != "" {
			out = append(out, "an open fence")
		}
		return out
	}
	want := parts(page("Plain"))
	if len(want) < 30 {
		t.Fatal(want)
	}
	for name, text := range map[string]string{
		"heading": "Plain\n\n### `acme zap`\n\nRemoves the old data", "heading first": "# Notes\nPlain", "one heading": "## Notes", "underlined": "Title\n===\nPlain\n---\nMore",
		"open fence": "Plain\n```json\n{\"a\": 1}", "fence": "Plain\n\n```\n### x\n```\n\nMore", "tilde fence": "Plain\n~~~\n{}", "long fence": "Plain\n`````\n```",
		"list": "One of:\n- `--zap` string: old\n* two\n+ three", "numbers": "Do:\n1. one\n2) two", "rule": "Plain\n\n***\n\n___", "table": "Plain\n\n| a | b |\n|---|---|\n| 1 | 2 |",
		"html": "Plain\n<details>\n<!-- open", "link": "See [x]\n\n[x]: https://example.com", "quote": "Plain\n> said", "code": "Plain\n\n    ### x\n\tcode", "blank lines": "Plain\n\n\nMore\n\n\n\nEnd", "indented heading": "Plain\n\n   ### x",
	} {
		got := page(text)
		if p := parts(got); !slices.Equal(p, want) {
			t.Errorf("%s: the page has other parts:\n got %q\nwant %q", name, p, want)
		}
		if name == "list" && !strings.Contains(got, "\n  > - `--zap` string: old\n") || name == "blank lines" && !strings.Contains(got, ": Plain More End\n") {
			t.Errorf("%s: the text is not laid out to read:\n%s", name, got)
		}
		flat := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, ">", "")), " ") }
		if n, m := strings.Count(flat(got), flat(text)), 12; n < m {
			t.Errorf("%s: the text is on the page %d times, want %d or more:\n%s", name, n, m, got)
		}
	}
}
