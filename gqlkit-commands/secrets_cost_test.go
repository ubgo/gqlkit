package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const costSDL = `
scalar Map
type Row { id: ID! key: String! code: Int! note: String }
input Bulk { tags: [String!] secrets: [Login!] }
input Login { name: String! password: String! }
type Query { rows: [Row!]! pick(id: ID!): Row! }
type Mutation { load(input: Bulk!): Boolean send(data: Map): Boolean }`

// costRow is a row with two secrets of its own.
func costRow(i int) string {
	return fmt.Sprintf(`{"id":"r%d","key":"key-%d-Zq%dx","code":%d,"note":"row %d"}`, i, i*7919, i, 100000+i, i)
}

func costRows(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = costRow(i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// costTexts are n values as a JSON list, each made by format.
func costTexts(n int, format string) string {
	texts := make([]string, n)
	for i := range texts {
		texts[i] = fmt.Sprintf(format, i)
	}
	b, _ := json.Marshal(texts)
	return string(b)
}

// costCase is a run whose secrets, or values, grow with n.
type costCase struct {
	name    string
	n       int
	code    int
	stdin   func(n int) string
	args    []string
	hook    bool // an after and a before hook without NeedsSecrets
	answer  func(n int, req Request) *Response
	handler func(n int) Handler
}

func costAnswer(n int, req Request) *Response {
	switch {
	case strings.Contains(req.Document, "rows"):
		return &Response{Data: json.RawMessage(`{"rows":` + costRows(n) + `}`)}
	case strings.Contains(req.Document, "pick("):
		return &Response{Data: json.RawMessage(`{"pick":` + costRow(req.Variables["id"].(int)) + `}`)}
	}
	return &Response{Data: json.RawMessage(`{"load":true,"send":true}`)}
}

// costRefused answers with an error that quotes the variables or the data.
func costRefused(n int, req Request) *Response {
	resp := costAnswer(n, req)
	said := string(resp.Data)
	if len(req.Variables) > 0 {
		b, _ := json.MarshalIndent(req.Variables, "", " ")
		said = string(b)
	}
	return &Response{Errors: []GraphQLError{{Message: "got invalid value " + said}}, Data: resp.Data}
}

func costBulk(format string) func(int) string {
	return func(n int) string { return `{"tags":` + costTexts(n, format) + `}` }
}

func costLogins(n int) string {
	logins := make([]map[string]string, n)
	for i := range logins {
		logins[i] = map[string]string{"name": fmt.Sprint("alice", i), "password": fmt.Sprintf("pw-%d-Kx", i*7919)}
	}
	b, _ := json.Marshal(map[string]any{"secrets": logins})
	return string(b)
}

func costCases() []costCase {
	load := []string{"load", "--input-json", "-"}
	return []costCase{
		{name: "an after hook on rows with secrets", n: 1500, args: []string{"rows"}, hook: true, answer: costAnswer},
		{name: "an error that quotes the answer's secrets", n: 1000, args: []string{"rows"}, answer: costRefused, code: commandspec.ExitPartial},
		{name: "a hook on an error in many pieces", n: 1000, code: commandspec.ExitPartial, args: []string{"rows"}, hook: true, answer: func(n int, req Request) *Response {
			resp := costAnswer(n, req)
			var rows []any
			_ = json.Unmarshal([]byte(costRows(n)), &rows)
			resp.Errors = []GraphQLError{{Message: "no", Extensions: map[string]any{"rows": rows}}}
			return resp
		}},
		{name: "an error that quotes the input", n: 5000, stdin: costBulk("tag-%d"), args: load, answer: costRefused, code: commandspec.ExitPartial},
		{name: "one of short values", n: 5000, stdin: costBulk("%x"), args: load, answer: costRefused, code: commandspec.ExitPartial},
		{name: "one of values in other letters", n: 3000, stdin: costBulk("ключ%dя"), args: load, answer: costRefused, code: commandspec.ExitPartial},
		{name: "one of values that start alike", n: 5000, stdin: costBulk("acme-key-0000000-%d"), args: load, answer: costRefused, code: commandspec.ExitPartial},
		{name: "hooks on secrets in the input", n: 1500, stdin: costLogins, args: load, hook: true, answer: costRefused, code: commandspec.ExitPartial},
		{name: "a handler that prints secrets as keys and values", n: 3000, args: []string{"run", "-o", "json"}, answer: costAnswer, handler: func(int) Handler {
			return func(c *Ctx) error {
				var out struct{ Rows []struct{ Key string } }
				if err := c.Query("{ rows { id key code } }", nil, &out); err != nil {
					return err
				}
				uses := map[string]any{}
				for i, r := range out.Rows {
					uses[r.Key] = []any{i, r.Key}
				}
				return c.Print(uses)
			}
		}},
		{name: "a handler that sends secrets on under a hook", n: 1500, args: []string{"run"}, hook: true, answer: costAnswer, handler: func(int) Handler {
			return func(c *Ctx) error {
				var out struct{ Rows []any }
				if err := c.Query("{ rows { id key code } }", nil, &out); err != nil {
					return err
				}
				b, _ := json.Marshal(out.Rows)
				return c.Query("mutation($d: Map) { send(data: $d) } # "+string(b), map[string]any{"d": out.Rows}, nil)
			}
		}},
		{name: "a handler that calls and prints in turn", n: 150, args: []string{"run", "-o", "json"}, hook: true, answer: costAnswer, handler: func(n int) Handler {
			return func(c *Ctx) error {
				for i := range n {
					var out struct{ Pick any }
					if err := c.Query("query($id: ID!) { pick(id: $id) { id key code } }", map[string]any{"id": i}, &out); err != nil {
						return err
					}
					if err := c.Print(out.Pick); err != nil {
						return err
					}
				}
				return nil
			}
		}},
	}
}

func costList(t testing.TB, hooked bool) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, costSDL, commandgen.Config{Scalars: map[string]string{"Map": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Row.key", "Row.code"}
		m.Field("load").Whole("input").Secret = hooked
		if hooked {
			refs := []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}}
			m.Hooks.Before, m.Hooks.After = refs, refs
		}
		m.Add(runCommand(nil))
		return nil
	})))
}

func (tc costCase) run(t testing.TB, n int) result {
	args := tc.args
	if tc.hook && args[0] == "load" {
		args = []string{"load", "--input-json-stdin"}
	}
	stdin := ""
	if tc.stdin != nil {
		stdin = tc.stdin(n)
	}
	s := &modelServer{}
	return runModelApp(t, costList(t, tc.hook), s, func(a *App) {
		if tc.hook {
			a.Hook("spy", func(h *HookCtx) error {
				if strings.Contains(fmt.Sprint(h), "-Zq1x") || strings.Contains(fmt.Sprint(h), "-Kx") {
					return errors.New("the hook saw a secret")
				}
				return nil
			})
		}
		a.Handle("run", func(c *Ctx) error {
			if tc.handler == nil {
				return nil
			}
			return tc.handler(n)(c)
		})
	}, func(o *Options) {
		o.Stdin = strings.NewReader(stdin)
		o.Send = func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			resp := tc.answer(n, req)
			resp.Data = picked(req.Document, resp.Data)
			return resp, nil
		}
	}, args...)
}

// I52, I57 (class guard): what the run spends on keeping its secrets, in a
// hook, an error line, a dry run and a print, grows with their number, not
// with its square. Four times as many take about four times as long; the
// square is sixteen. Only two sizes on one machine are compared, the best of
// a few runs each, so a slow or a busy machine changes nothing.
func TestKeepingSecretsCostsTheirSize(t *testing.T) {
	matrix(t)
	const more, most = 4, 9
	for _, tc := range costCases() {
		t.Run(tc.name, func(t *testing.T) {
			best := func(n int) time.Duration {
				least := time.Duration(0)
				for range 3 {
					start := time.Now()
					r := tc.run(t, n)
					took := time.Since(start)
					if r.code != tc.code || strings.Contains(r.stdout+r.stderr, "-Zq1x") {
						t.Fatalf("n %d: exit %d %.200s %.200s", n, r.code, r.stdout, r.stderr)
					}
					if least == 0 || took < least {
						least = took
					}
				}
				return least
			}
			var few, many time.Duration
			for range 3 {
				few, many = best(tc.n), best(more*tc.n)
				if many < most*few {
					t.Logf("%d: %s, %d: %s", tc.n, few, more*tc.n, many)
					return
				}
			}
			t.Errorf("%d take %s, %d take %s: more than %d times as long", tc.n, few, more*tc.n, many, most)
		})
	}
}

// lateCancel is a context that ends at the n-th look at it.
type lateCancel struct {
	context.Context
	left int
}

func (c *lateCancel) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// I56 (class guard): Ctrl-C ends every search for secrets where it is: what
// a before and an after hook get and the error line, at any look at the
// context. The run says interrupted, exit 130, whatever error it had, and
// the hook does not run. A search that was ended left nothing behind: the
// next one finds every secret.
func TestCtrlCEndsTheSearchForSecrets(t *testing.T) {
	matrix(t)
	const n = 3000
	rows := json.RawMessage(`{"rows":` + costRows(n) + `}`)
	var vars map[string]any
	if err := json.Unmarshal(rows, &vars); err != nil {
		t.Fatal(err)
	}
	doc := "query($rows: Map) { rows { id key code } } # " + string(rows)
	for name, do := range map[string]func(inv *invocation) error{
		"before hook": func(inv *invocation) error {
			sent := vars
			return inv.runBeforeHooks(&call{command: "rows", doc: doc, vars: vars}, &sent)
		},
		"after hook": func(inv *invocation) error {
			return inv.runAfterHooks(&call{command: "rows", doc: doc, vars: vars}, &Response{Data: rows, Errors: []GraphQLError{{Message: string(rows)}}})
		},
		"error line": func(inv *invocation) error {
			e, _ := inv.errorLine(Exit(1, "refused", string(rows)))
			return e
		},
	} {
		looks := 0
		for at := 0; ; at++ {
			saw := ""
			list := costList(t, true)
			a, err := Mount(appRoot(), list, Options{Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil }})
			if err != nil {
				t.Fatal(err)
			}
			a.Hook("spy", func(h *HookCtx) error {
				saw = fmt.Sprint(h.Document, h.Variables, string(h.Data), h.Errors)
				return nil
			})
			inv := a.inv
			inv.answers.add(heldAnswer{call: &call{doc: "{ rows { id key code } }"}, data: rows})
			inv.seen.answer(rows)
			ctx := &lateCancel{Context: context.Background(), left: at + 1} // the first look is errorLine's own
			inv.ctx = ctx
			err = do(inv)
			var e *Error
			if stopped := ctx.left < 0; !stopped {
				looks = at
				if strings.Contains(fmt.Sprint(saw, err), "-Zq1x") {
					t.Errorf("%s: a secret shows: %.300s", name, fmt.Sprint(saw, err))
				}
				break
			}
			if !errors.As(err, &e) || e.Exit != commandspec.ExitInterrupted || saw != "" {
				t.Errorf("%s, stopped at look %d: %.200v, the hook saw %.100q; want interrupted", name, at, err, saw)
			}
			inv.ctx = context.Background()
			if err = do(inv); strings.Contains(fmt.Sprint(saw, err), "-Zq1x") || name != "error line" && saw == "" {
				t.Errorf("%s, once more after look %d: a secret shows, or the hook did not run: %.300s", name, at, fmt.Sprint(saw, err))
			}
			if at > 3 {
				at += 15 // the ends differ, not each step between
			}
		}
		if looks < 3 {
			t.Errorf("%s: the search looked at the context %d times only", name, looks)
		}
	}
}
