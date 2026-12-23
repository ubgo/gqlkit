package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"examples/commands/paging/cmdlist"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `go run ./gen`),
// and checks the compiled List() is the very model the hooks built.
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", "cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `go run ./gen`", name)
		}
	}
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}

// wantSummary is what `go run ./gen` prints; the paging guide quotes it.
const wantSummary = `paged:
  activity list (activity): cursor
  collection list (collections): relay
  customer list (customers): cursor
  event list (events): cursor
  invoice list (invoices): offset
  log list (logs): page
  order list (orders): offset
  product list (products): relay
  report list (reports): page
  review list (reviews): cursor
not paged (fetched once, as the server answers):
  featured-product list (featuredProducts)
hints (nothing changed; a hook can switch these on):
  featured-product list: featuredProducts looks like relay paging; page it in a hook: m.Page(m.Field("featuredProducts"), commandspec.PagingSpec{Style: "relay"})
notes:
  command featured-product list: query featuredProducts has no known verb (rename it in a hook to choose)
`

func TestSummary(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Summary.Text(); got != wantSummary {
		t.Errorf("summary:\n%s\nwant:\n%s", got, wantSummary)
	}
}

// TestStyleAloneNeedsTheWholeShape pins the errors the paging guide's
// pitfalls quote: a style alone on a field without that shape, and a page
// style that cannot tell where the pages end.
func TestStyleAloneNeedsTheWholeShape(t *testing.T) {
	cases := map[string]struct {
		field string
		spec  commandspec.PagingSpec
		want  string
	}{
		"relay on an offset list": {"orders", commandspec.PagingSpec{Style: commandspec.PagingRelay}, `commandgen: hook: Edit orders: Page order list: orders does not have the relay shape (arguments first and after, an answer with pageInfo { hasNextPage endCursor } and a list in nodes or edges.node); name its parts (Limit, Cursor, Next, HasNext, Items)`},
		"page with no end":        {"reports", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Items: ".rows"}, `commandgen: hook: Edit reports: Page reports: style page needs HasNext, TotalPages or Limit (a short page ends it) to know where the pages end`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			hook := commandgen.Hook(func(m *commandgen.Model) error {
				return m.Edit(c.field, func(cmd *commandspec.Command) error { return m.Page(cmd, c.spec) })
			})
			_, err := commandgen.Build(config(".."), hook)
			if err == nil || err.Error() != c.want {
				t.Errorf("error:\n%v\nwant:\n%s", err, c.want)
			}
		})
	}
}
