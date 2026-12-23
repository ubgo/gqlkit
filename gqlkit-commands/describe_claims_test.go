package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// rowsSDL: a paged list whose page-size argument is named limit, with the
// API's own text on it.
const rowsSDL = `
type Row { id: ID! }
type Query {
  "Rows of a table."
  rows(
    "How many rows the page holds: 1 to 200."
    limit: Int
    offset: Int
  ): [Row!]!
}
`

// describe --json describes a page-size argument the runner's --limit
// fills with the runner's text, as help and llms.txt do. v0.1.2 gave the
// API's ("How many rows the page holds") while help said "stop after N
// items".
func TestDescribeLimitUsesTheRunnersText(t *testing.T) {
	t.Parallel()
	list := genList(t, rowsSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Page(m.Field("rows"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
	}))
	e := newEnv(t, list)
	r := e.run("", "describe", "row", "list", "--json")
	if r.code != 0 {
		t.Fatalf("describe: exit %d %s", r.code, r.stderr)
	}
	if strings.Contains(r.stdout, "How many rows the page holds") || !strings.Contains(r.stdout, `"doc":"stop after N items"`) {
		t.Errorf("describe --json describes --limit with the API's text:\n%s", r.stdout)
	}
	if h := e.run("", "row", "list", "--help"); !strings.Contains(h.stdout, "stop after N items") {
		t.Errorf("help of --limit:\n%s", h.stdout)
	}
}
