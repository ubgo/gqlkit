package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I2: a Confirm.When with more than one result never asked:
// `.roles[] == "owner"` gives one result per role, and the runner took
// anything but exactly one result as no. One rule now holds for every
// number and kind of results, in every mode: it asks when any result is
// true as jq says it (not false, not null), does not ask when none is, and
// refuses the run when the expression fails, also after a first result.
func TestConfirmConditionAsksOnAnyTrueResult(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { a: Int } type Mutation { grant(id: ID!, roles: [String!]!, tags: [String!]): Boolean }`
	const (
		asks    = commandspec.ExitConfirmationRequired
		runs    = commandspec.ExitOK
		refused = commandspec.ExitAPIError
	)
	for when, want := range map[string]map[string]int{ // by --roles, "" is no item
		`.roles[] == "owner"`:             {"": runs, "owner": asks, "viewer": runs, "viewer,owner": asks, "owner,viewer": asks, "viewer,editor": runs},
		`.roles[] | select(. == "owner")`: {"": runs, "owner": asks, "viewer,owner": asks, "viewer,editor": runs},
		`.roles | any(. == "owner")`:      {"": runs, "owner": asks, "viewer,owner": asks, "viewer,editor": runs},
		`empty`:                           {"owner,viewer": runs},
		`null`:                            {"owner": runs},
		`null, null`:                      {"owner": runs},
		`null, false`:                     {"owner": runs},
		`false, true`:                     {"owner": asks},
		`true, false`:                     {"owner": asks},
		`null, "no"`:                      {"owner": asks},
		`0`:                               {"owner": asks},
		`""`:                              {"owner": asks},
		`[]`:                              {"owner": asks},
		`{}, false`:                       {"owner": asks},
		`error("x")`:                      {"owner": refused},
		`false, error("x")`:               {"owner": refused},
		`true, error("x")`:                {"owner": refused},
		`.tags[]`:                         {"owner": refused}, // not given: null has no items
	} {
		for _, mode := range []string{"", commandspec.ModeReplace, commandspec.ModeWrap} {
			list := genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Flags.Lists.Comma = commandspec.CommaAll
				c := m.Field("grant")
				if mode != "" {
					c.Custom = &commandspec.CustomSpec{Mode: mode}
				}
				c.Confirm = &commandspec.Confirm{When: when}
				return nil
			}))
			for roles, code := range want {
				e := newEnv(t, list)
				e.fake.on("grant", `true`)
				e.setup = func(a *App) {
					switch mode {
					case commandspec.ModeReplace:
						a.Handle("grant", func(c *Ctx) error { _, err := c.Call("grant", nil); return err })
					case commandspec.ModeWrap:
						a.Wrap("grant", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
					}
				}
				r := e.run("", "grant", "--id=g1", "--roles="+roles)
				if sent := len(e.fake.requests()); r.code != code || (sent == 1) != (code == runs) || code == refused && !strings.Contains(r.stderr, "Confirm.When") {
					t.Errorf("When %s, mode %q, roles %q: exit %d, %d sent; want exit %d: %s", when, mode, roles, r.code, sent, code, r.stderr)
				}
			}
		}
	}
}

// The same class, the other jq expressions a run goes by: a paging path
// that gave several results read as "nothing there", which ends the list
// early with exit 0. Every path of an answer that paging reads, with none,
// one and two results.
func TestPagingPathsReadOneResult(t *testing.T) {
	t.Parallel()
	const sdl = `type Row { id: ID! } type Page { rows: [Row!]! more: Boolean next: String pages: Int }
type Query { rows(size: Int, after: String, page: Int): Page! }`
	paths := map[string]func(p *commandspec.PagingSpec, path string){
		"HasNext":    func(p *commandspec.PagingSpec, path string) { p.HasNext = path },
		"Next":       func(p *commandspec.PagingSpec, path string) { p.Next = path },
		"TotalPages": func(p *commandspec.PagingSpec, path string) { p.TotalPages = path },
	}
	for name, set := range paths {
		for path, want := range map[string]int{`empty`: commandspec.ExitOK, `null`: commandspec.ExitOK, `null, null`: commandspec.ExitAPIError, `.rows[] | .id`: commandspec.ExitAPIError} {
			spec := commandspec.PagingSpec{Style: commandspec.PagingCursor, Items: ".rows", Limit: "size", Cursor: "after", Next: ".next"}
			if name == "TotalPages" {
				spec = commandspec.PagingSpec{Style: commandspec.PagingPage, Items: ".rows", Limit: "size", Page: "page"}
			}
			e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				return pageBy(m, "rows", spec)
			})))
			e.edit = func(l *commandspec.List) { set(l.Command(l.Commands[0].Name).Paging, path) }
			e.fake.on("rows", `{"rows":[{"id":"1"},{"id":"2"}],"more":true,"next":null,"pages":1}`)
			r := e.run("", decodeList(t, e.list).Commands[0].Name, "--all")
			if name == "HasNext" && want == commandspec.ExitOK {
				want = commandspec.ExitPartial // the page has a hasNext that says nothing
			}
			if r.code != want || want == commandspec.ExitAPIError && !strings.Contains(r.stderr, "Paging."+name) {
				t.Errorf("%s %s: exit %d, want %d: %s%s", name, path, r.code, want, r.stdout, r.stderr)
			}
		}
	}
}
