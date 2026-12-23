package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pagedAnswers are what the Go code of a wrapped or a replaced list command
// may do with the pages' items, none of which changes them.
var pagedAnswers = map[string]func(c *Ctx, res *Result) *Result{
	"as it is": func(_ *Ctx, res *Result) *Result { return res },
	"Raw set": func(_ *Ctx, res *Result) *Result {
		res.Raw = append(json.RawMessage(" "), res.Raw...)
		return res
	},
	"its own Result": func(_ *Ctx, res *Result) *Result { return &Result{Raw: res.Raw} },
}

// TestCustomPagedCommandPrintsAsTheGeneratedOne (class guard, I66 of blind
// test 7): a list command left alone, wrapped and replaced × what the Go code
// does with the items × --all, --limit × every paging style × pipe,
// terminal, --jq, table, yaml: the same bytes. In a pipe a wrapped command
// printed one array where describe and the docs say one item per line.
func TestCustomPagedCommandPrintsAsTheGeneratedOne(t *testing.T) {
	t.Parallel()
	plain := decodeList(t, pagingListSized(t, 2))
	for _, unwrap := range []bool{true, false} {
		plain.Output.Unwrap = commandspec.Ptr(unwrap)
		for _, style := range pagingStyles {
			run := func(mode, answer string, tty bool, args []string) result {
				l := commandspec.Clone(plain)
				if mode != "" {
					l.Command(style).Custom = &commandspec.CustomSpec{Mode: mode}
				}
				e := newEnv(t, listJSON(t, l))
				e.tty = [3]bool{false, tty, false}
				srv := &pagedServer{style: style, total: 5, unsaid: 2}
				e.fake.handlers[style] = srv.handle
				every := everyHandler(new(error))
				change := pagedAnswers[answer]
				e.setup = func(a *App) {
					every(a)
					switch mode {
					case commandspec.ModeWrap:
						a.Wrap(style, func(c *Ctx, next func() (*Result, error)) (*Result, error) {
							res, err := next()
							if err != nil {
								return nil, err
							}
							return change(c, res), nil
						})
					case commandspec.ModeReplace:
						a.Handle(style, func(c *Ctx) error {
							res, err := c.Call(style, nil)
							if err != nil {
								return err
							}
							return c.Print(change(c, res))
						})
					}
				}
				return e.run("", append([]string{style}, args...)...)
			}
			for _, args := range [][]string{{"--all"}, {"--limit", "3"}, {"--all", "--json"}, {"--all", "--jq", ".[].id"}, {"--all", "-o", "table"}, {"--limit", "3", "-o", "yaml"}} {
				for _, tty := range []bool{false, true} {
					want := run("", "", tty, args)
					if want.code != 0 || want.stdout == "" {
						t.Fatalf("%s %v: exit %d %s", style, args, want.code, want.stderr)
					}
					for _, mode := range []string{commandspec.ModeWrap, commandspec.ModeReplace} {
						for answer := range pagedAnswers {
							if got := run(mode, answer, tty, args); got != want {
								t.Errorf("%s %v, %s, %s, terminal %v, unwrap %v: exit %d, printed %q, want %q %s", style, args, mode, answer, tty, unwrap, got.code, got.stdout, want.stdout, got.stderr)
							}
						}
					}
				}
			}
		}
	}
}

// TestUnprintedPagesSayTheAnswerWasPartial (class guard, I60 of blind test
// 7): a paged run whose output cannot be written, after a page with data and
// errors was read, says both (exit 12), by every format, alone and wrapped, whether the
// disk was full from the start or in the middle. A streamed list said only
// the full disk.
func TestUnprintedPagesSayTheAnswerWasPartial(t *testing.T) {
	t.Parallel()
	schema := modelSchema(t, pagingSDL)
	list := genListWith(t, pagingSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", matrixPageSize
		return pageBy(m, "offset", commandspec.PagingSpec{Style: commandspec.PagingOffset})
	}))
	for _, mode := range []string{"", commandspec.ModeWrap} {
		for _, args := range [][]string{{"--all"}, {"--limit", "9"}, {"--all", "-o", "table"}, {"--all", "--jq", "."}, {"--all", "-o", "yaml"}} {
			for bad := 1; bad <= 3; bad++ {
				for _, room := range []int{0, 20, 100} {
					l := decodeList(t, list)
					if mode != "" {
						l.Command("offset").Custom = &commandspec.CustomSpec{Mode: mode}
					}
					s := &modelServer{schema: schema, total: 9}
					sent := 0
					s.fail = func(n int, _ Request, ok *Response) (*Response, error) {
						sent = n
						if n == bad {
							ok.Errors = []GraphQLError{{Message: "one row is unreadable", Path: []any{"offset", 1}}}
						}
						return ok, nil
					}
					r := runModelApp(t, l, s, func(a *App) {
						if mode != "" {
							a.Wrap("offset", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
						}
					}, func(o *Options) { o.Stdout = io.Writer(&fullDisk{left: room}) }, append([]string{"offset"}, args...)...)
					label := fmt.Sprintf("offset %v, wrapped %v, page %d partial, room for %d", args, mode != "", bad, room)
					line := r.errLine(t)
					says := strings.Contains(line.Message, "one row is unreadable") && len(line.Path) == 2
					if r.code != commandspec.ExitOutputFailed || !strings.Contains(line.Message, "no space left") || says != (sent >= bad) {
						t.Errorf("%s: %d pages read, exit %d: %s", label, sent, r.code, r.stderr)
					}
				}
			}
		}
	}
}
