package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// noAnswerSDL has a command of every kind that sends.
const noAnswerSDL = `
type Item { id: ID! }
type ItemPage { items: [Item!]! next: String }
type Me { teamId: ID! }
type Query {
  item(id: ID!): Item
  items: [Item!]!
  total: Int!
  page(cursor: String): ItemPage!
  me: Me!
  mine(teamId: ID!): [Item!]!
  owned(ownerId: ID!): [Item!]!
}
type Mutation { drop(id: ID!): Boolean! rename(id: ID!): Item }
`

// noAnswerWay is a command line and how many of its requests get a real
// answer before the one that gets none.
type noAnswerWay struct {
	name  string
	args  []string
	good  int
	shown string // what an earlier page had printed
}

var noAnswerWays = []noAnswerWay{
	{name: "query for one object", args: []string{"item", "--id", "i1"}},
	{name: "query for a scalar", args: []string{"total"}},
	{name: "mutation", args: []string{"drop", "--id", "i1"}},
	{name: "mutation of a nullable object", args: []string{"rename", "--id", "i1"}},
	{name: "list", args: []string{"items"}},
	{name: "one page", args: []string{"page"}},
	{name: "first page", args: []string{"page", "--all"}},
	{name: "later page, streamed", args: []string{"page", "--all"}, good: 1, shown: "{\"id\":\"i1\"}\n"},
	{name: "later page, collected", args: []string{"page", "--all", "--jq", "length"}, good: 1},
	{name: "fallback lookup", args: []string{"mine"}},
	{name: "command after a lookup", args: []string{"mine"}, good: 1},
	{name: "resolver", args: []string{"owned"}},
	{name: "app lookup (Query)", args: []string{"run", "value"}},
	{name: "api graphql query", args: []string{"api", "graphql", "--query", "{ total }"}},
	{name: "api graphql mutation", args: []string{"api", "graphql", "--query", `mutation { drop(id: "i1") }`}},
	{name: "Ctx.Call of a query", args: []string{"run", "call"}},
	{name: "Ctx.Call of a mutation", args: []string{"run", "drop"}},
	{name: "Ctx.CallAll", args: []string{"run", "all"}},
	{name: "Ctx.Query", args: []string{"run", "query"}},
	{name: "Ctx.Query with no out", args: []string{"run", "query-nil"}},
}

func noAnswerList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, noAnswerSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{
			"teamId": {Fallback: &commandspec.Fallback{Query: "{ me { teamId } }", Pick: ".me.teamId"}},
			"asked":  {},
		}
		if err := m.FillAll("teamId", "teamId"); err != nil {
			return err
		}
		resolveAll(m, "ownerId", &commandspec.Resolve{Query: "{ me { teamId } }", Pick: ".me.teamId"})
		m.Add(&commandspec.Command{Name: "run", Kind: commandspec.KindCustom, Summary: "Run a case", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"case"}}})
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items"})
	}))
}

// noAnswerHandler runs one of the ways a handler sends. What it prints
// says the handler was told all is well.
func noAnswerHandler(c *Ctx) error {
	var err error
	switch c.Args[0] {
	case "value":
		_, _, err = c.Value("asked")
	case "call":
		_, err = c.Call("item", map[string]any{"id": "i1"})
	case "drop":
		_, err = c.Call("drop", map[string]any{"id": "i1"})
	case "page":
		_, err = c.Call("page", nil)
	case "print":
		var r *Result
		if r, err = c.Call("item", map[string]any{"id": "i1"}); err == nil {
			return c.Print(r)
		}
	case "partial":
		var r *Result
		if r, err = c.CallAll("page", nil); err == nil {
			err = r.Partial()
		}
	case "all":
		_, err = c.CallAll("page", nil)
	case "query":
		var out map[string]any
		err = c.Query("{ total }", nil, &out)
	case "query-nil":
		err = c.Query(`mutation { drop(id: "i1") }`, nil, nil)
	}
	if err != nil {
		return err
	}
	return c.Print("done")
}

// runNoAnswer runs a way through send, whose first good requests get a
// real answer.
func runNoAnswer(t *testing.T, list []byte, way noAnswerWay, bad Sender) result {
	t.Helper()
	var out, errOut bytes.Buffer
	n := 0
	a, err := Mount(appRoot(), decodeList(t, list), Options{
		Send: func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
			if n++; n > way.good {
				return bad(ctx, cmd, req)
			}
			if req.Command == commandspec.LookupCommand {
				return &Response{Data: json.RawMessage(`{"me":{"teamId":"t1"}}`)}, nil
			}
			return &Response{Data: json.RawMessage(`{"page":{"items":[{"id":"i1"}],"next":"c2"}}`)}, nil
		},
		Value: func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
			if name != "asked" {
				return "", false, nil
			}
			_, err := Query(ctx, "{ me { teamId } }", nil)
			return "t1", err == nil, err
		},
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("run", noAnswerHandler)
	code := a.Run(way.args)
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// checkNoAnswer: the run failed with exit 1, api_error, and printed no
// more than the pages it had.
func checkNoAnswer(t *testing.T, label string, way noAnswerWay, r result) {
	t.Helper()
	if r.stderr == "" {
		t.Errorf("%s: exit %d, printed %q, and no error", label, r.code, r.stdout)
		return
	}
	if line := r.errLine(t); r.code != commandspec.ExitAPIError || line.Code != commandspec.CodeAPIError || r.stdout != way.shown {
		t.Errorf("%s: exit %d, printed %q, error %s", label, r.code, r.stdout, r.stderr)
	}
}

// H51: a 2xx status other than 200 whose body is not GraphQL (a gateway's
// sign-in page, an empty 204) was a success: a delete that never ran
// printed null with exit 0, a get said "not found", a list was empty. No
// answer that is not GraphQL may read as done or as absent, whatever the
// status and the body, by every way a run sends.
func TestNoGraphQLAnswerIsNoSuccess(t *testing.T) {
	t.Parallel()
	bodies := []string{``, `<html>Sign in</html>`, `{}`, `null`, `[]`, `"ok"`, `{"ok":true}`, `{"data":null}`, `{"data": null, "errors": []}`, `{"data":null,"extensions":{"a":1}}`, `{"message":"Accepted"}`, `{"code":"record.not_found","message":"queued"}`, `{"error":"later"}`}
	list := noAnswerList(t)
	for _, status := range []int{200, 201, 202, 203, 204, 205, 206, 207, 226, 299} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			for _, body := range bodies {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(status)
					_, _ = io.WriteString(w, body) // refused for a 204: no body
				}))
				for _, way := range noAnswerWays {
					checkNoAnswer(t, fmt.Sprintf("%s, HTTP %d %q", way.name, status, body), way, runNoAnswer(t, list, way, HTTPSender(srv.URL, nil)))
				}
				srv.Close()
			}
		})
	}
}

// H7: the same from an app's own Send that returns a Response with no data
// and no errors.
func TestOwnSenderWithNoAnswerIsNoSuccess(t *testing.T) {
	t.Parallel()
	list := noAnswerList(t)
	for _, status := range []int{0, 200, 202, 204} {
		for name, resp := range map[string]Response{
			"empty":         {},
			"null":          {Data: json.RawMessage(`null`)},
			"spaced null":   {Data: json.RawMessage(" null\n")},
			"empty errors":  {Data: json.RawMessage(`null`), Errors: []GraphQLError{}},
			"no data bytes": {Data: json.RawMessage{}},
			"extensions":    {Extensions: map[string]any{"requestId": "r1"}},
		} {
			for _, way := range noAnswerWays {
				send := func(context.Context, *cobra.Command, Request) (*Response, error) {
					out := resp
					out.Status, out.RequestID = status, "req_1"
					return &out, nil
				}
				r := runNoAnswer(t, list, way, send)
				checkNoAnswer(t, fmt.Sprintf("%s, own Send, %s, status %d", way.name, name, status), way, r)
				if r.stderr != "" && r.errLine(t).RequestID != "req_1" {
					t.Errorf("%s, %s: the request id is not in the line: %s", way.name, name, r.stderr)
				}
			}
		}
	}
}

// H7: null where the root field's type is non-null, with no error beside
// it, is an answer no GraphQL server gives: exit 1. A nullable field's
// null stays what it was (not found, null).
func TestNullForANonNullRootFieldIsRefused(t *testing.T) {
	t.Parallel()
	list := noAnswerList(t)
	for _, tc := range []struct {
		field string
		args  []string
		exit  int
		code  string
	}{
		{"drop", []string{"drop", "--id", "i1"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
		{"total", []string{"total"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
		{"items", []string{"items"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
		{"page", []string{"page"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
		{"drop", []string{"run", "drop"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
		{"page", []string{"run", "page"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
		{"item", []string{"item", "--id", "i1"}, commandspec.ExitNotFound, commandspec.CodeNotFound},
		{"rename", []string{"rename", "--id", "i1"}, commandspec.ExitOK, ""},
		{"page", []string{"page", "--all"}, commandspec.ExitAPIError, commandspec.CodeAPIError},
	} {
		for _, withErrors := range []bool{false, true} {
			resp := Response{Data: json.RawMessage(`{"` + tc.field + `":null}`)}
			exit, code := tc.exit, tc.code
			if withErrors {
				resp.Errors = []GraphQLError{{Message: "no", Extensions: map[string]any{"code": "LOCKED"}}}
				exit, code = commandspec.ExitAPIError, "LOCKED"
			}
			r := runNoAnswer(t, list, noAnswerWay{args: tc.args}, func(context.Context, *cobra.Command, Request) (*Response, error) {
				out := resp
				return &out, nil
			})
			got := ""
			if r.stderr != "" {
				got = r.errLine(t).Code
			}
			if r.code != exit || got != code || exit == commandspec.ExitAPIError && r.stdout != "" {
				t.Errorf("%v (errors %v): exit %d %q, want %d %q; printed %q, error %s", tc.args, withErrors, r.code, got, exit, code, r.stdout, r.stderr)
			}
		}
	}
}

// An after hook sees answers only: with none, it does not run.
func TestAfterHookDoesNotRunWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	var ran sync.Map
	e := newEnv(t, genListWith(t, noAnswerSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.After = []commandspec.HookRef{{Hook: "log", Commands: []string{"*"}}}
		return nil
	})))
	e.fake.handlers["drop"] = func(gqlReq) (int, string, map[string]string) { return 202, `queued`, nil }
	e.setup = func(a *App) {
		a.Hook("log", func(*HookCtx) error { ran.Store("log", true); return nil })
	}
	r := e.run("", "drop", "--id", "i1")
	if _, did := ran.Load("log"); did || r.code != commandspec.ExitAPIError {
		t.Errorf("hook ran: %v, exit %d %s", did, r.code, r.stderr)
	}
}
