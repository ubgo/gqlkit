package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

const droppedSDL = `
type Query {
  window(limit: Int, offset: Int): Window!
  relay(first: Int, after: String): Relay!
  number(page: Int): Number!
}
type Window { rows: [Row!]! total: Int! took: Int! }
type Relay { rows: [Row!]! pageInfo: PageInfo! count: Int! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Number { rows: [Row!]! info: Info! }
type Info { more: Boolean! note: String! }
type Row { id: ID! }
`

const droppedMain = `package main

import (
	"context"
	"os"

	"example.com/fixtures/list"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

var pages = map[string]string{
	"window": "{\"window\":{\"rows\":[{\"id\":\"1\"}],\"total\":1,\"took\":3}}",
	"relay":  "{\"relay\":{\"rows\":[{\"id\":\"1\"}],\"pageInfo\":{\"hasNextPage\":false,\"endCursor\":\"c\"},\"count\":7}}",
	"number": "{\"number\":{\"rows\":[{\"id\":\"1\"}],\"info\":{\"more\":false,\"note\":\"n\"}}}",
}

func main() {
	root := &cobra.Command{Use: "acme", SilenceUsage: true}
	app := list.MustMount(root, list.Code{}, commands.Options{Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
		return &commands.Response{Data: []byte(pages[r.Operation])}, nil
	}})
	commands.End(app.Execute(os.Args[1:]))
}
`

// TestADroppedFieldThePagingReads: FilterFields keeps a field out of what is
// printed, also where the paging has to ask for it.
func TestADroppedFieldThePagingReads(t *testing.T) {
	t.Parallel()
	dropped := FilterFields(func(d *ast.Definition, f *ast.FieldDefinition) bool {
		return d.Name+"."+f.Name != "Window.total" && d.Name != "PageInfo" && d.Name+"."+f.Name != "Info.more"
	})
	hook := func(m *Model) error {
		m.App.Name = "acme"
		return steps(
			m.Page(m.Field("window"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows", Total: "total"}),
			m.Page(m.Field("relay"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "rows"}),
			m.Page(m.Field("number"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", HasNext: "info.more", Items: "rows"}),
		)
	}
	bin := program(t, droppedSDL, droppedMain, Config{}, hook, dropped)
	for args, want := range map[string]string{
		"window":             `{"rows":[{"id":"1"}],"took":3}`,
		"relay":              `{"rows":[{"id":"1"}],"count":7}`, // nothing is left of pageInfo
		"number":             `{"rows":[{"id":"1"}],"info":{"note":"n"}}`,
		"window --all":       `{"id":"1"}`,
		"window --jq .total": `null`,
	} {
		if out, err := runOnce(t, bin, nil, args); err != nil || strings.TrimSpace(out) != want {
			t.Errorf("%s: %v\n%swant %s", args, err, out, want)
		}
	}
	m, err := front(t, droppedSDL, Config{}, dropped, Hook(hook))
	if err != nil {
		t.Fatal(err)
	}
	if notes := strings.Join(m.g.makeSummary().Notes, "\n"); !strings.Contains(notes, "command window: the paging reads total, which FilterFields drops") {
		t.Errorf("the summary does not say so:\n%s", notes)
	}
	// A format cannot read what is not there.
	_, err = front(t, droppedSDL, Config{}, dropped, Hook(hook), Hook(func(m *Model) error {
		m.Field("window").Output = &commandspec.CommandOutput{From: "[{total}]", Columns: commandspec.Columns("total")}
		return nil
	}))
	if err == nil || !strings.Contains(err.Error(), "total") {
		t.Errorf("a column of a dropped field: %v", err)
	}
}
