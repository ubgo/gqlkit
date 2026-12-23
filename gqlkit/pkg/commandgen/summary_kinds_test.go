package commandgen

import (
	"slices"
	"strings"
	"testing"
)

// The summary's "not paged" part lists the queries that read as a list and
// are fetched once: never a mutation, whatever it answers (a list, a
// connection, a page-like object), since a mutation is never paged; the
// summary's JSON (Unpaged) and its text alike. Blind test 3 (D21): a
// mutation answering a list was listed as "not paged".
func TestSummaryNotPagedListsQueriesOnly(t *testing.T) {
	t.Parallel()
	const sdl = `
type W { id: ID! }
type WEdge { node: W! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type WConnection { edges: [WEdge!]! pageInfo: PageInfo! }
type WPage { items: [W!]! total: Int }
type Query {
  ws: [W!]!
  wConn(first: Int, after: String): WConnection!
  wPage(page: Int): WPage!
  w(id: ID!): W
}
type Mutation {
  relabelWs(ids: [ID!]!): [W!]!
  moveWs(first: Int, after: String): WConnection!
  pageWs(page: Int): WPage!
  touchW(id: ID!): W
}`
	res, err := gen(t, sdl, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	var fields []string
	for _, c := range res.Summary.Unpaged {
		fields = append(fields, c.Field)
	}
	slices.Sort(fields)
	if want := []string{"wConn", "wPage", "ws"}; !slices.Equal(fields, want) {
		t.Errorf("not paged: %v, want %v", fields, want)
	}
	text := res.Summary.Text()
	for _, m := range []string{"relabelWs", "moveWs", "pageWs", "touchW"} {
		if _, part, _ := strings.Cut(text, "not paged"); strings.Contains(strings.Split(part, "hints")[0], "("+m+")") {
			t.Errorf("the summary lists mutation %s as not paged:\n%s", m, text)
		}
	}
}
