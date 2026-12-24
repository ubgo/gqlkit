package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const notWholeSDL = `
type Query { item(id: ID!): Item page(limit: Int, cursor: String): Page! }
type Mutation { drop(id: ID!): Boolean! }
type Item { id: ID! name: String }
type Page { items: [Item!]! next: String }
`

// notWholeAnswers are the answers that are not whole, by the command a
// handler asks for: what the API gives, and the code of the error.
var notWholeAnswers = []struct {
	name, cmd, code string
	resp            func(cursor string) *Response
}{
	{"an error with a code", "item", "SHARD_DOWN", func(string) *Response { return withErrors(`{"item":{"id":"i1","name":null}}`, "SHARD_DOWN") }},
	{"an error with none", "item", commandspec.CodePartial, func(string) *Response { return withErrors(`{"item":{"id":"i1","name":null}}`, "") }},
	{"a change that failed", "drop", "READ_ONLY", func(string) *Response { return withErrors(`{"drop":false}`, "READ_ONLY") }},
	{"an error on the second page", "page", "SHARD_DOWN", func(cursor string) *Response {
		if cursor == "" {
			return &Response{Data: json.RawMessage(`{"page":{"items":[{"id":"i1"}],"next":"c2"}}`)}
		}
		return withErrors(`{"page":{"items":[],"next":null}}`, "SHARD_DOWN")
	}},
	{"a cursor twice", "page", commandspec.CodePagingLoop, func(string) *Response {
		return &Response{Data: json.RawMessage(`{"page":{"items":[{"id":"i1"}],"next":"c2"}}`)}
	}},
	{"more than one run collects", "page", commandspec.CodePagingCapped, func(cursor string) *Response {
		return &Response{Data: json.RawMessage(`{"page":{"items":[{"id":"i1"},{"id":"i2"},{"id":"i3"}],"next":"c` + cursor + `"}}`)}
	}},
}

func withErrors(data, code string) *Response {
	e := GraphQLError{Message: "shard 2 is down"}
	if code != "" {
		e.Extensions = map[string]any{"code": code}
	}
	return &Response{Data: json.RawMessage(data), Errors: []GraphQLError{e}}
}

// notWholeUse is what Go code does with a Result, and the exit it leads to
// when the answer is not whole. want 0: the code dealt with it.
type notWholeUse struct {
	name string
	do   func(c *Ctx, r *Result) error
	want int
}

var notWholeUses = []notWholeUse{
	{"nothing", func(*Ctx, *Result) error { return nil }, 11},
	{"decodes and prints its own", func(c *Ctx, r *Result) error {
		var v any
		return errors.Join(r.Decode(&v), c.Print(map[string]any{"mine": true}))
	}, 11},
	{"writes to stdout", func(c *Ctx, _ *Result) error { _, err := fmt.Fprintln(c.Stdout, `{"mine":true}`); return err }, 11},
	{"prints its Raw", func(c *Ctx, r *Result) error { return c.Print(r.Raw) }, 11},
	{"prints a Result of its own", func(c *Ctx, r *Result) error { return c.Print(&Result{Raw: r.Raw}) }, 11},
	{"ends silently with 0", func(*Ctx, *Result) error { return SilentExit(0) }, 11},
	{"prints it", func(c *Ctx, r *Result) error { return c.Print(r) }, 11},
	{"prints a copy", func(c *Ctx, r *Result) error { mine := *r; return c.Print(&mine) }, 11},
	{"prints it changed", func(c *Ctx, r *Result) error { r.Raw = json.RawMessage(`{"mine":true}`); return c.Print(r) }, 11},
	{"returns Partial", func(_ *Ctx, r *Result) error { return r.Partial() }, 11},
	{"prints it and goes on", func(c *Ctx, r *Result) error { _ = c.Print(r); return nil }, 0},
	{"prints a copy and goes on", func(c *Ctx, r *Result) error { mine := *r; _ = c.Print(&mine); return nil }, 0},
	{"asks Partial and goes on", func(_ *Ctx, r *Result) error { _ = r.Partial(); return nil }, 0},
	{"fails", func(*Ctx, *Result) error { return Exit(70, "mine", "mine") }, 70},
	{"ends silently", func(*Ctx, *Result) error { return SilentExit(4) }, 4},
}

// notWholeRun runs args in an app whose added command "run", whose replaced
// command and whose wrapped one all use do; ask is what "run" calls.
func notWholeRun(t *testing.T, list []byte, send Sender, ask string, do func(*Ctx, *Result) error, args ...string) result {
	t.Helper()
	e := newEnv(t, list)
	call := func(c *Ctx, name string) error {
		var r *Result
		var err error
		if name == "page" {
			r, err = c.CallAll(name, nil)
		} else {
			r, err = c.Call(name, map[string]any{"id": "i1"})
		}
		if err != nil || r == nil {
			return err
		}
		return do(c, r)
	}
	e.setup = func(a *App) {
		answersWith(a, send)
		a.Handle("run", func(c *Ctx) error { return call(c, ask) })
		for _, name := range []string{"item", "drop", "page"} {
			if a.list.Command(name).Custom == nil {
				continue
			}
			if a.list.Command(name).Custom.Mode == commandspec.ModeReplace {
				a.Handle(name, func(c *Ctx) error { return call(c, name) })
				continue
			}
			a.Wrap(name, func(c *Ctx, next func() (*Result, error)) (*Result, error) {
				r, err := next()
				if err != nil || r == nil {
					return nil, err
				}
				return nil, do(c, r)
			})
		}
	}
	return e.run("", args...)
}

// answersWith gives a test's app another Send.
func answersWith(a *App, send Sender) { a.opts.Send = send }

func notWholeList(t *testing.T, mode string) []byte {
	return genListWith(t, notWholeSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Paging.MaxItems = 2
		m.Add(runCommand(nil))
		if mode != commandspec.ModeAdd {
			for _, c := range []string{"item", "drop", "page"} {
				m.Field(c).Custom = &commandspec.CustomSpec{Mode: mode}
			}
		}
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items", Limit: "limit"})
	}))
}

// K8: a handler that checked the error of c.Call or c.CallAll and printed its
// own value lost the error of an answer that was not whole: exit 0, nothing
// on stderr. Every such answer x what Go code does with it x the three
// kinds of Go code ends as the code decided, or with the error's line.
func TestAnAnswerThatIsNotWholeIsReported(t *testing.T) {
	t.Parallel()
	whole := map[string]string{"item": `{"item":{"id":"i1","name":"a"}}`, "drop": `{"drop":true}`, "page": `{"page":{"items":[{"id":"i1"}],"next":null}}`}
	for _, mode := range []string{commandspec.ModeAdd, commandspec.ModeReplace, commandspec.ModeWrap} {
		list := notWholeList(t, mode)
		for _, ans := range notWholeAnswers {
			t.Run(mode+"/"+ans.name, func(t *testing.T) {
				t.Parallel()
				args := []string{"run"}
				if mode != commandspec.ModeAdd {
					if args = []string{ans.cmd, "--id", "i1"}; ans.cmd == "page" {
						args = []string{"page", "--all"}
					}
				}
				for _, use := range notWholeUses {
					bad := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
						cursor, _ := req.Variables["cursor"].(string)
						return ans.resp(cursor), nil
					}
					good := func(context.Context, *cobra.Command, Request) (*Response, error) {
						return &Response{Data: json.RawMessage(whole[ans.cmd])}, nil
					}
					r := notWholeRun(t, list, bad, ans.cmd, use.do, args...)
					if r.code != use.want {
						t.Errorf("%s: exit %d, want %d (stdout %q, stderr %q)", use.name, r.code, use.want, r.stdout, r.stderr)
					} else if use.want == commandspec.ExitPartial {
						if e := r.errLine(t); e.Code != ans.code || strings.Count(r.stderr, "\n") != 1 {
							t.Errorf("%s: stderr %q, want one line of code %s", use.name, r.stderr, ans.code)
						}
					}
					want := use.want
					if want == commandspec.ExitPartial {
						want = commandspec.ExitOK
					}
					if r := notWholeRun(t, list, good, ans.cmd, use.do, args...); r.code != want {
						t.Errorf("%s, a whole answer: exit %d, want %d (%s)", use.name, r.code, want, r.stderr)
					}
					sent := 0
					r = notWholeRun(t, list, func(context.Context, *cobra.Command, Request) (*Response, error) { sent++; return nil, nil }, ans.cmd, use.do, append(args, "--dry-run")...)
					if r.code != 0 || sent > 0 {
						t.Errorf("%s, a dry run: exit %d, %d sent (%s)", use.name, r.code, sent, r.stderr)
					}
				}
			})
		}
	}
}

// Several calls: one that was dealt with does not hide another, and the
// first of those left is the error, also when they run at once.
func TestSeveralAnswersThatAreNotWhole(t *testing.T) {
	t.Parallel()
	list := notWholeList(t, commandspec.ModeAdd)
	send := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		id, _ := req.Variables["id"].(string)
		if id == "fine" {
			return &Response{Data: json.RawMessage(`{"item":{"id":"fine","name":"a"}}`)}, nil
		}
		return withErrors(`{"item":{"id":"i1","name":null}}`, strings.ToUpper(id)), nil
	}
	for _, tc := range []struct {
		name, code string
		do         func(c *Ctx, _ *Result) error
	}{
		{"both left", "FIRST", func(c *Ctx, _ *Result) error {
			_, err := c.Call("item", map[string]any{"id": "second"})
			return err
		}},
		{"the first printed", "SECOND", func(c *Ctx, r *Result) error {
			_ = c.Print(r)
			_, err := c.Call("item", map[string]any{"id": "second"})
			return err
		}},
		{"the last is whole", "FIRST", func(c *Ctx, _ *Result) error {
			r, err := c.Call("item", map[string]any{"id": "fine"})
			return errors.Join(err, c.Print(r))
		}},
		{"many at once", "FIRST", func(c *Ctx, _ *Result) error {
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() { _, _ = c.Call("item", map[string]any{"id": "second"}) })
			}
			wg.Wait()
			return nil
		}},
	} {
		first := func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
			if req.Variables["id"] == "i1" {
				req.Variables = map[string]any{"id": "first"}
			}
			return send(ctx, cmd, req)
		}
		r := notWholeRun(t, list, first, "item", tc.do, "run")
		if r.code != commandspec.ExitPartial || r.errLine(t).Code != tc.code {
			t.Errorf("%s: exit %d, %q, want 11 with code %s", tc.name, r.code, r.stderr, tc.code)
		}
	}
}

// A hook that holds the handler's Ctx and calls with it is Go code of the
// run too.
func TestAHookOfTheRunThatCalls(t *testing.T) {
	t.Parallel()
	for _, before := range []bool{true, false} {
		list := genListWith(t, notWholeSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Add(runCommand(nil))
			on := []commandspec.HookRef{{Hook: "look", Commands: []string{"drop"}}}
			if before {
				m.Hooks.Before = on
			} else {
				m.Hooks.After = on
			}
			return nil
		}))
		e := newEnv(t, list)
		e.setup = func(a *App) {
			answersWith(a, func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
				if req.Kind == commandspec.KindMutation {
					return &Response{Data: json.RawMessage(`{"drop":true}`)}, nil
				}
				return withErrors(`{"item":{"id":"i1","name":null}}`, "SHARD_DOWN"), nil
			})
			var run *Ctx
			a.Hook("look", func(*HookCtx) error { _, err := run.Call("item", map[string]any{"id": "i1"}); return err })
			a.Handle("run", func(c *Ctx) error {
				run = c
				r, err := c.Call("drop", map[string]any{"id": "i1"})
				return errors.Join(err, c.Print(r))
			})
		}
		if r := e.run("", "run"); r.code != commandspec.ExitPartial || r.errLine(t).Code != "SHARD_DOWN" || r.stdout != "true\n" {
			t.Errorf("before %v: exit %d, stdout %q, stderr %q", before, r.code, r.stdout, r.stderr)
		}
	}
}
