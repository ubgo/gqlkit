package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestBadOutputSendsNothing (regression): an unknown -o or a --jq that does
// not parse was found when the answer was printed, after the mutation had
// run: the command failed with exit 2 and had changed the data.
func TestBadOutputSendsNothing(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Todo { id: ID! } type Query { todo: Todo } type Mutation { addTodo: Todo! dropTodo: Todo! }`,
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Field("dropTodo").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			return nil
		}))
	for _, command := range []string{"todo add", "drop-todo", "api graphql --query mutation{addTodo{id}}"} {
		for _, flags := range [][]string{{"-o", "tabel"}, {"--jq", ".["}, {"--jq", "nosuch(.)"}} {
			e := newEnv(t, list)
			e.setup = func(a *App) {
				a.Wrap("drop-todo", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
			}
			e.fake.on("addTodo", `{"id":"1"}`)
			e.fake.on("dropTodo", `{"id":"1"}`)
			if r := e.run("", append(strings.Fields(command), flags...)...); r.code != 2 || e.sent != 0 {
				t.Errorf("%s %v: exit %d, %d requests sent; want exit 2 and none: %s", command, flags, r.code, e.sent, r.stderr)
			}
		}
	}
}

const pagedSDL = `
type Todo { id: ID! }
type Page { rows: [Todo!]! more: Boolean! }
type Query { byOffset(limit: Int!, offset: Int!): [Todo!]! byPage(size: Int!, page: Int!): Page! }
`

// TestLimitTakesOneOrMore: --limit 0 and --limit -1 printed every item.
func TestLimitTakesOneOrMore(t *testing.T) {
	t.Parallel()
	e := newEnv(t, pagedList(t))
	for _, v := range []string{"0", "-1", "1.5", "ten"} {
		if r := e.run("", "by-offset", "--limit", v); r.code != 2 || e.sent != 0 || !strings.Contains(r.stderr, "1 or more") {
			t.Errorf("--limit %s: exit %d, sent %d, %s", v, r.code, e.sent, r.stderr)
		}
	}
}

func pagedList(t *testing.T) []byte {
	return genListWith(t, pagedSDL, commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if err := m.Page(m.Field("byOffset"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Max: 50}); err != nil {
			return err
		}
		return m.Page(m.Field("byPage"), commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "size", Page: "page", HasNext: ".more", Items: ".rows"})
	}))
}

// TestRequiredPagingArguments (regression): when the schema requires the
// page size or position, --all still asked the person for them ("--page is
// required"), though the runner fills them on every page.
func TestRequiredPagingArguments(t *testing.T) {
	t.Parallel()
	list := pagedList(t)
	for _, tc := range []struct {
		args string
		want map[string]float64
	}{
		{"by-offset", map[string]float64{"limit": 50, "offset": 0}},
		{"by-offset --all", map[string]float64{"limit": 50, "offset": 0}},
		{"by-offset --limit 3", map[string]float64{"limit": 3, "offset": 0}},
		{"by-offset --offset 20", map[string]float64{"limit": 50, "offset": 20}},
		{"by-page", map[string]float64{"size": 100, "page": 1}},
		{"by-page --all", map[string]float64{"size": 100, "page": 1}},
		{"by-page --page 4 --size 10", map[string]float64{"size": 10, "page": 4}},
	} {
		e := newEnv(t, list)
		e.fake.on("byOffset", `[{"id":"1"}]`)
		e.fake.on("byPage", `{"rows":[{"id":"1"}],"more":false}`)
		r := e.run("", strings.Fields(tc.args)...)
		if r.code != 0 || len(e.fake.requests()) != 1 {
			t.Errorf("%s: exit %d, %d requests, %s", tc.args, r.code, len(e.fake.requests()), r.stderr)
			continue
		}
		for k, want := range tc.want {
			if got := e.fake.requests()[0].Variables[k]; got != want {
				t.Errorf("%s: sent %s %v, want %v", tc.args, k, got, want)
			}
		}
	}
	if r := newEnv(t, list).run("", "by-page", "--help"); strings.Contains(r.stdout, "(required)") {
		t.Errorf("help marks an argument the runner fills as required:\n%s", r.stdout)
	}
}

// TestRowsPathWithCollectedItems (regression): a table's From leads from
// the whole answer to its rows. --all and --jq '.rows' already have the
// rows, and the table was empty.
func TestRowsPathWithCollectedItems(t *testing.T) {
	t.Parallel()
	list := genListWith(t, pagedSDL, commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		c := m.Field("byPage")
		c.Output = &commandspec.CommandOutput{From: ".rows", Columns: commandspec.Columns("id")}
		return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "size", Page: "page", HasNext: ".more", Items: ".rows"})
	}))
	for _, args := range []string{"", "--all", "--limit 5", "--jq .rows"} {
		e := newEnv(t, list)
		e.fake.on("byPage", `{"rows":[{"id":"t_1"}],"more":false}`)
		if r := e.run("", strings.Fields("by-page -o table "+args)...); r.code != 0 || r.stdout != "ID\nt_1\n" {
			t.Errorf("%q: exit %d %q %s", args, r.code, r.stdout, r.stderr)
		}
	}
}
