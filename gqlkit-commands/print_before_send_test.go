package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// printSDL has an answer of every shape: one object, a list of objects, a
// list of plain values, a plain value and a page, as queries and as
// mutations.
const printSDL = `
type Owner { name: String! }
type Item { id: ID! name: String! owner: Owner! tags: [String!]! }
type ItemPage { items: [Item!]! total: Int! }
type Query {
  "One item" one(id: ID!): Item!
  "Every item" many: [Item!]!
  "Words" words: [String!]!
  "How many" count: Int!
  "A page" page(limit: Int, offset: Int): ItemPage!
}
type Mutation {
  "Drop one" drop(id: ID!): Boolean!
  "Make one" make(name: String!): Item!
  "Make some" makeMany: [Item!]!
  "Make words" makeWords: [String!]!
}`

// printFormats are list-wide formats of every kind, each written for one
// shape of answer, so most commands cannot print most of them.
var printFormats = map[string]*commandspec.Format{
	"names": {Kind: commandspec.FormatLines, Path: ".name"},
	"self":  {Kind: commandspec.FormatLines, Path: "."},
	"card":  {Kind: commandspec.FormatTemplate, Text: "{{.name}} is {{.id}}\n"},
	"each":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}}\n{{end}}"},
	"value": {Kind: commandspec.FormatTemplate, Text: "{{.}}\n"},
	"env":   {Kind: commandspec.FormatKeyValue, Key: "id", Value: "name", Style: commandspec.KVDotenv},
}

func printList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, printSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = printFormats
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
	})))
}

// TestNothingSentThatCannotPrint (B1, B2, B3): every format against every
// shape of answer, query and mutation, paged with and without --all, and
// --select of rows with no plain field. A run either prints its answer
// (never an empty output or "<no value>") or is refused with exit 2 before
// anything is sent: a mutation never runs only to fail at the printing.
func TestNothingSentThatCannotPrint(t *testing.T) {
	t.Parallel()
	commands := [][]string{
		{"one", "--id", "i1"}, {"many"}, {"words"}, {"count"}, {"page"}, {"page", "--all"},
		{"drop", "--id", "i1", "-y"}, {"make", "--name", "n"}, {"make-many"}, {"make-words"},
		{"one", "--id", "i1", "--select", "owner { name }"}, {"many", "--select", "owner { name }"},
		{"page", "--select", "owner { name }"}, {"page", "--all", "--select", "owner { name }"},
	}
	formats := []string{"json", "yaml", "table", "names", "self", "card", "each", "value", "env"}
	for _, args := range commands {
		for _, f := range formats {
			line := append(append([]string{}, args...), "-o", f)
			s := &modelServer{schema: modelSchema(t, printSDL), total: 3}
			r := runModelApp(t, printList(t), s, nil, nil, line...)
			name := fmt.Sprintf("%q", line)
			switch {
			case r.code == 0 && (strings.TrimSpace(r.stdout) == "" || strings.Contains(r.stdout, "<no value>")):
				t.Errorf("%s: exit 0 printing %q", name, r.stdout)
			case r.code == 0:
			case r.code != commandspec.ExitUsage:
				t.Errorf("%s: exit %d %s", name, r.code, r.stderr)
			case len(s.requests) > 0:
				t.Errorf("%s: refused after it was sent: %s", name, r.stderr)
			}
		}
	}
}

// TestAPIGraphQLRefusesBeforeSending (B3): api graphql reads the rows a
// format needs from its own document, so a table of no plain field is
// refused before the mutation runs, as a generated command's is.
func TestAPIGraphQLRefusesBeforeSending(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{
		`{ many { owner { name } } }`, `{ page { items { id } } }`, `mutation { makeMany { id name } }`, `mutation { make(name: "n") { owner { name } } }`,
	} {
		s := &modelServer{schema: modelSchema(t, printSDL), total: 3}
		r := runModelApp(t, printList(t), s, nil, nil, "api", "graphql", "--query", doc, "-o", "table")
		if r.code != commandspec.ExitUsage || len(s.requests) > 0 || !strings.Contains(r.stderr, "no plain fields") {
			t.Errorf("%s: exit %d, sent %d: %s", doc, r.code, len(s.requests), r.stderr)
		}
	}
	s := &modelServer{schema: modelSchema(t, printSDL), total: 3}
	if r := runModelApp(t, printList(t), s, nil, nil, "api", "graphql", "--query", `mutation { drop(id: "i1") }`, "-o", "table"); r.code != 0 || !strings.Contains(r.stdout, "true") {
		t.Errorf("a plain root field prints: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
}
