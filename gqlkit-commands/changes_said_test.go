package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const (
	saidMay     = " (the change was sent and may have run)"
	saidRan     = " (the change had run)"
	saidEarlier = " (an earlier change had run)"
)

// saidRun is one run of the test's app: its API and what the app does.
type saidRun struct {
	answer  http.HandlerFunc // nil: a row
	send    func(url string) Sender
	before  Hook
	after   Hook
	secrets bool // after is registered with NeedsSecrets
	format  Renderer
	then    func(c *Ctx) error // what a handler does after its request
	args    []string
	stdout  io.Writer
}

// says answers with a status and a body.
func says(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); _, _ = io.WriteString(w, body) }
}

// hangsUp reads the request and closes the connection after some bytes.
func hangsUp(first string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_, _ = io.WriteString(conn, first)
			_ = conn.Close()
		}
	}
}

// failing is a Sender that sends nothing and returns err.
func failing(err error) func(string) Sender {
	return func(string) Sender {
		return func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, err }
	}
}

// sendsTo is HTTPSender to another address than the API's.
func sendsTo(to string) func(string) Sender {
	return func(string) Sender { return HTTPSender(to, nil) }
}

func throughClient(c *http.Client) func(string) Sender {
	return func(url string) Sender { return HTTPSenderWith(c, url, nil) }
}

// lateFailures are the ways a run fails, by what became of its request:
// want is what its error says when that is a mutation. handler: only a handler can fail so.
var lateFailures = []struct {
	name    string
	want    string
	run     saidRun
	exit    int
	handler bool
}{
	{name: "a before hook fails", run: saidRun{before: func(*HookCtx) error { return errors.New("no") }}, exit: 1},
	{name: "a before hook panics", run: saidRun{before: func(*HookCtx) error { panic("no") }}, exit: 1},
	{name: "a bad flag", run: saidRun{args: []string{"--nope"}}, exit: 2},
	{name: "no server", run: saidRun{send: sendsTo("http://127.0.0.1:1/query")}, exit: 8},
	{name: "no such host", run: saidRun{send: sendsTo("http://no-such-host.invalid/query")}, exit: 8},
	{name: "no scheme", run: saidRun{send: sendsTo("localhost:8080/query")}, exit: 8},
	{name: "a wrong scheme", run: saidRun{send: sendsTo("htp://example.com/query")}, exit: 8},
	{name: "prepare refuses", run: saidRun{send: func(url string) Sender {
		return HTTPSender(url, func(*http.Request) error { return errors.New("no token") })
	}}, exit: 8},
	{name: "prepare refuses with an exit of the app's", run: saidRun{send: func(url string) Sender {
		return HTTPSender(url, func(*http.Request) error { return Exit(70, "no_profile", "no profile") })
	}}, exit: 70},
	{name: "an app's client cannot connect", run: saidRun{send: failing(&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")})}, exit: 8},
	{name: "a sender asks to sign in", run: saidRun{send: failing(Exit(3, "unauthenticated", "sign in"))}, exit: 3},

	{name: "the API refuses", run: saidRun{answer: says(200, `{"data":null,"errors":[{"message":"no.","path":["FIELD"]}]}`)}, exit: 1},
	{name: "the API refuses the document", run: saidRun{answer: says(400, `{"errors":[{"message":"no","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`)}, exit: 9},
	{name: "HTTP 401", run: saidRun{answer: says(401, ``)}, exit: 3},
	{name: "HTTP 409", run: saidRun{answer: says(409, `{"message":"exists"}`)}, exit: 6},

	{name: "hung up", want: saidMay, run: saidRun{answer: hangsUp("")}, exit: 8},
	{name: "hung up in the answer", want: saidMay, run: saidRun{answer: hangsUp("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{\"data\":")}, exit: 8},
	{name: "a timeout", want: saidMay, run: saidRun{answer: func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}, send: throughClient(&http.Client{Timeout: 100 * time.Millisecond})}, exit: 8},
	{name: "a transport that says nothing", want: saidMay, run: saidRun{send: throughClient(&http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("lost") })})}, exit: 8},
	{name: "a first try lost, a second not sent", want: saidMay, run: saidRun{answer: hangsUp(""), send: func(url string) Sender {
		return func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
			if resp, err := HTTPSender(url, nil)(ctx, cmd, req); err == nil {
				return resp, nil
			}
			return HTTPSender("http://127.0.0.1:1/query", nil)(ctx, cmd, req)
		}
	}}, exit: 8},
	{name: "HTTP 500", want: saidMay, run: saidRun{answer: says(500, `{"message":"boom"}`)}, exit: 8},
	{name: "HTTP 502 page", want: saidMay, run: saidRun{answer: says(502, `<html>`)}, exit: 8},
	{name: "a code that means unavailable", want: saidMay, run: saidRun{answer: says(200, `{"errors":[{"message":"busy","path":["FIELD"],"extensions":{"code":"BUSY"}}]}`)}, exit: 8},
	{name: "an error below the change", want: saidMay, run: saidRun{answer: says(200, `{"data":null,"errors":[{"message":"no","path":["FIELD","id"]}]}`)}, exit: 1},
	{name: "a page", want: saidMay, run: saidRun{answer: says(200, `<html>`)}, exit: 1},
	{name: "no content", want: saidMay, run: saidRun{answer: says(204, ``)}, exit: 1},
	{name: "the wrong shape", want: saidMay, run: saidRun{answer: says(200, `{"data":{"FIELD":3}}`)}, exit: 1},
	{name: "a sender fails", want: saidMay, run: saidRun{send: failing(errors.New("lost"))}, exit: 8},
	{name: "a sender fails with an exit of the app's", want: saidMay, run: saidRun{send: failing(Exit(70, "wrong_endpoint", "no API there"))}, exit: 70},
	{name: "a sender gives nothing", want: saidMay, run: saidRun{send: failing(nil)}, exit: 1},
	{name: "a sender panics", want: saidMay, run: saidRun{send: func(string) Sender {
		return func(context.Context, *cobra.Command, Request) (*Response, error) { panic("SEKRIT") }
	}}, exit: 1},

	{name: "an after hook fails", want: saidRan, run: saidRun{after: func(*HookCtx) error { return errors.New("no") }}, exit: 1},
	{name: "an after hook refuses with an exit", run: saidRun{after: func(*HookCtx) error { return Exit(71, "odd", "odd") }}, exit: 71},
	{name: "an after hook panics", want: saidRan, run: saidRun{after: func(*HookCtx) error { panic("SEKRIT") }}, exit: 1},
	{name: "an after hook leaves no JSON", want: saidRan, run: saidRun{after: func(h *HookCtx) error { h.Data = []byte("{"); return nil }}, exit: 1},
	{name: "a format fails", want: saidRan, run: saidRun{args: []string{"-o", "card"}, format: func(io.Writer, any) error { return errors.New("no") }}, exit: 12},
	{name: "a format panics", want: saidRan, run: saidRun{args: []string{"-o", "card"}, format: func(io.Writer, any) error { panic("SEKRIT") }}, exit: 1},
	{name: "jq fails", want: saidRan, run: saidRun{args: []string{"--jq", "[.. | strings] | .[-1] | fromjson | .x"}}, exit: 12},
	{name: "a full disk", want: saidRan, run: saidRun{stdout: &fullDisk{}}, exit: 12},
	{name: "a part of the answer", want: saidRan, run: saidRun{answer: says(200, `{"data":{"FIELD":{"id":"1"}},"errors":[{"message":"no","path":["FIELD","id"]}]}`)}, exit: 11},

	{name: "a handler fails after", want: saidRan, run: saidRun{then: func(*Ctx) error { return errors.New("no") }}, exit: 1, handler: true},
	{name: "a handler ends with an exit", want: saidRan, run: saidRun{then: func(*Ctx) error { return Exit(72, "later", "later.") }}, exit: 72, handler: true},
	{name: "a handler panics after", want: saidRan, run: saidRun{then: func(*Ctx) error { panic("SEKRIT") }}, exit: 1, handler: true},
	{name: "a handler's next read fails", want: saidRan, run: saidRun{then: func(c *Ctx) error { _, err := c.Call("fail", nil); return err }}, exit: 8, handler: true},
	{name: "a handler's next change is refused", want: saidEarlier, run: saidRun{then: func(c *Ctx) error { _, err := c.Call("deny", nil); return err }}, exit: 4, handler: true},
}

const saidSDL = `
type Row { id: ID }
type Query { box(id: ID!): Row fail: Row }
type Mutation { drop(id: ID!): Row deny: Row }
`

// saidList is the test's app, its API commands wrapped or not.
func saidList(t *testing.T, wrap bool) []byte {
	t.Helper()
	return genListWith(t, saidSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "before", Commands: []string{"*"}}}
		m.Hooks.After = []commandspec.HookRef{{Hook: "after", Commands: []string{"*"}}}
		m.Output.Formats = map[string]*commandspec.Format{"card": {Kind: commandspec.FormatGo}}
		m.Errors.Exact = map[string]int{"BUSY": commandspec.ExitUnavailable}
		if wrap {
			for _, f := range []string{"box", "drop"} {
				m.Field(f).Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			}
		}
		for _, name := range []string{"call", "query"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Send by " + name, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		return nil
	}))
}

// run runs one way of sending field, a query or a mutation.
func (r saidRun) run(t *testing.T, list []byte, wrap bool, way, field string) (int, Error, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		switch {
		case bytes.Contains(body, []byte("fail")):
			says(503, "")(w, req)
		case bytes.Contains(body, []byte("deny")):
			says(403, "")(w, req)
		case r.answer != nil:
			r.answer(fieldWriter{w, field}, req)
		default:
			_, _ = io.WriteString(w, `{"data":{"`+field+`":{"id":"1"}}}`)
		}
	}))
	defer srv.Close()
	send := HTTPSender(srv.URL, nil)
	if r.send != nil {
		send = r.send(srv.URL)
	}
	var out, errOut bytes.Buffer
	opts := Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Send: send}
	if r.stdout != nil {
		opts.Stdout = r.stdout
	}
	a := MustMount(appRoot(), decodeList(t, list), opts)
	hookOr := func(h Hook) Hook {
		if h == nil {
			return func(*HookCtx) error { return nil }
		}
		return h
	}
	var needs []HookOption
	if r.secrets {
		needs = append(needs, NeedsSecrets)
	}
	a.Hook("before", hookOr(r.before))
	a.Hook("after", func(h *HookCtx) error {
		if h.Command == "fail" || h.Command == "deny" {
			return nil
		}
		return hookOr(r.after)(h)
	}, needs...)
	a.Format("card", func(w io.Writer, v any) error {
		if r.format == nil {
			return nil
		}
		return r.format(w, v)
	})
	kind := "query"
	if field == "drop" {
		kind = "mutation"
	}
	doc := kind + ` { ` + field + `(id: "1") { id } }`
	after := func(c *Ctx, v any) error {
		if r.then != nil {
			return r.then(c)
		}
		return c.Print(v)
	}
	a.Handle("call", func(c *Ctx) error {
		res, err := c.Call(field, map[string]any{"id": "1"})
		if err != nil {
			return err
		}
		return after(c, res)
	})
	a.Handle("query", func(c *Ctx) error {
		var v any
		if err := c.Query(doc, nil, &v); err != nil {
			return err
		}
		return after(c, v)
	})
	if wrap {
		for _, f := range []string{"box", "drop"} {
			a.Wrap(f, func(c *Ctx, next func() (*Result, error)) (*Result, error) {
				res, err := next()
				if err == nil && r.then != nil {
					err = r.then(c)
				}
				return res, err
			})
		}
	}
	args := map[string][]string{"generated": {field, "--id", "1"}, "wrapped": {field, "--id", "1"}, "raw": {"api", "graphql", "--query", doc}}[way]
	if args == nil {
		args = []string{way}
	}
	code := a.Run(append(slices.Clone(args), r.args...))
	var line Error
	if err := json.Unmarshal(errOut.Bytes(), &line); err != nil {
		t.Errorf("%s %s: exit %d, no error line: %q", way, field, code, errOut.String())
	}
	return code, line, errOut.String()
}

// fieldWriter puts the field's name in a body.
type fieldWriter struct {
	http.ResponseWriter
	field string
}

func (w fieldWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w fieldWriter) Write(b []byte) (int, error) {
	_, err := w.ResponseWriter.Write(bytes.ReplaceAll(b, []byte("FIELD"), []byte(w.field)))
	return len(b), err
}

// TestEveryFailureSaysWhatBecameOfTheChange (class guard, I79 and I80 of
// blind test 7): every way a run fails (before the request leaves, sent and
// no usable answer, refused, answered) × a query and a mutation × a
// generated command, a wrapped one, Ctx.Call, Ctx.Query and api graphql:
// after a mutation was sent the message says that the change ran or may
// have, before that and after a refusal it says nothing, and a query's
// never does. Before, a lost answer read as "cannot be reached, retry
// later" and a hook that failed on a done change as a refused one.
func TestEveryFailureSaysWhatBecameOfTheChange(t *testing.T) {
	t.Parallel()
	lists := map[bool][]byte{false: saidList(t, false), true: saidList(t, true)}
	for _, f := range lateFailures {
		for _, way := range []string{"generated", "wrapped", "call", "query", "raw"} {
			if f.handler && (way == "generated" || way == "raw") {
				continue
			}
			for _, field := range []string{"box", "drop"} {
				want := f.want
				if field == "box" {
					want = "" // the later change of a handler was refused
				}
				exit := f.exit
				if exit == commandspec.ExitPartial && way == "query" && field == "box" {
					exit = commandspec.ExitAPIError // c.Query hands no data over
				}
				code, line, all := f.run.run(t, lists[way == "wrapped"], way == "wrapped", way, field)
				if code != exit || line.Exit != exit {
					t.Errorf("%s, %s %s: exit %d, want %d: %s", f.name, way, field, code, exit, all)
				}
				if said := strings.Contains(line.Message, "change"); said != (want != "") || !strings.HasSuffix(line.Message, want) || strings.Contains(all, "SEKRIT") {
					t.Errorf("%s, %s %s: want %q at the end: %s", f.name, way, field, want, all)
				}
			}
		}
	}
}

// An after hook that fails on an answer the API refused leaves the API's
// code, exit, path and words; an exit the hook chose for it is its own.
func TestAFailedAfterHookKeepsTheAPIsCode(t *testing.T) {
	t.Parallel()
	list := saidList(t, false)
	refused := says(200, `{"data":null,"errors":[{"message":"locked","path":["FIELD"],"extensions":{"code":"BUSY"}}]}`)
	for name, tc := range map[string]struct {
		after Hook
		code  string
		exit  int
		says  string
	}{
		"fails":          {func(*HookCtx) error { return errors.New("no") }, "BUSY", 8, "locked; an after hook failed too: no"},
		"leaves no JSON": {func(h *HookCtx) error { h.Data = []byte("{"); return nil }, "BUSY", 8, "locked; an after hook failed too: box: the data an after hook left is not JSON"},
		"chooses":        {func(*HookCtx) error { return Exit(70, "locked_box", "the box is locked") }, "locked_box", 70, "the box is locked"},
	} {
		code, line, all := saidRun{answer: refused, after: tc.after}.run(t, list, false, "generated", "box")
		if code != tc.exit || line.Code != tc.code || line.Message != tc.says || tc.exit == 8 && len(line.Path) != 1 {
			t.Errorf("%s: exit %d: %s", name, code, all)
		}
	}
}

// A raw document with several changes: an error of one says nothing of the
// others.
func TestOneRefusedChangeOfSeveral(t *testing.T) {
	t.Parallel()
	for doc, tc := range map[string]struct{ answer, want string }{
		`mutation { drop(id: "1") { id } deny { id } }`:            {`{"data":{"drop":null,"deny":null},"errors":[{"message":"no","path":["drop"]}]}`, saidMay},
		`mutation { drop(id: "1") { id } deny2: deny { id } }`:     {`{"errors":[{"message":"bad document"}]}`, ""},
		`mutation { ...x } fragment x on Mutation { deny { id } }`: {`{"data":{"deny":null},"errors":[{"message":"no","path":["deny"]}]}`, ""},
	} {
		e := newEnv(t, saidList(t, false))
		e.setup = func(a *App) {
			for _, h := range []string{"before", "after"} {
				a.Hook(h, func(*HookCtx) error { return nil })
			}
			a.Format("card", func(io.Writer, any) error { return nil })
			for _, h := range []string{"call", "query"} {
				a.Handle(h, func(*Ctx) error { return nil })
			}
		}
		for _, f := range []string{"drop", "deny", "x", ""} {
			answersRaw(f, 200, tc.answer)(e, "")
		}
		res := e.run("", "api", "graphql", "--query", doc)
		var line Error
		_ = json.Unmarshal([]byte(res.stderr), &line)
		if res.code != 1 || strings.Contains(line.Message, "change") != (tc.want != "") || !strings.HasSuffix(line.Message, tc.want) {
			t.Errorf("%s: exit %d %s", doc, res.code, res.stderr)
		}
	}
}
