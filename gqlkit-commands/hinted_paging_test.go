package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestPagedAnswersWithTwoListsPrintTheItems (blind test 8, J15, J16): paged
// with the spec the summary's hint gives, or with the list it asks for, a run
// prints the orders of every page, never the warnings or the edges, and a
// short list of warnings ends nothing.
func TestPagedAnswersWithTwoListsPrintTheItems(t *testing.T) {
	t.Parallel()
	const sdl = `
type Order { id: ID! }
type Warning { code: String! }
type Edge { cursor: String! node: Order! }
type Two { warnings: [Warning!]! orders: [Order!]! total: Int }
type Conn { edges: [Edge!]! }
type Query { two(limit: Int, offset: Int): Two! conn(limit: Int, offset: Int): Conn! }`
	parts := commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}
	list := genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 2
		two, conn := parts, parts
		two.Items, conn.Items = ".orders", "[.edges[].node]"
		m.Field("conn").Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("ID=.id")}
		return do(m.Page(m.Field("two"), two), m.Page(m.Field("conn"), conn))
	}))
	pages := map[string][]string{
		"two":  {`{"warnings":[{"code":"slow"}],"orders":[{"id":"1"},{"id":"2"}],"total":3}`, `{"warnings":[],"orders":[{"id":"3"}],"total":3}`},
		"conn": {`{"edges":[{"cursor":"a","node":{"id":"1"}},{"cursor":"b","node":{"id":"2"}}]}`, `{"edges":[{"cursor":"c","node":{"id":"3"}}]}`},
	}
	for field, answers := range pages {
		for format, want := range map[string]string{"json": "{\"id\":\"1\"}\n{\"id\":\"2\"}\n{\"id\":\"3\"}", "table": "ID\n1\n2\n3"} {
			e := newEnv(t, list)
			e.fake.handlers[field] = func(r gqlReq) (int, string, map[string]string) {
				at, _ := r.Variables["offset"].(float64)
				return 200, `{"data":{"` + field + `":` + answers[int(at)/2] + `}}`, nil
			}
			r := e.run("", field, "--all", "-o", format)
			if got := strings.TrimSpace(r.stdout); r.code != 0 || got != want {
				t.Errorf("%s as %s: exit %d, %q, want %q %s", field, format, r.code, got, want, r.stderr)
			}
		}
	}
}
