package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// register wires every Go piece customSettings declares.
func register(a *App) {
	a.Handle("order summary", func(c *Ctx) error {
		vars := map[string]any{}
		if s := c.Flags.Strings("status"); len(s) > 0 {
			vars["status"] = s
		}
		res, err := c.Call("order list", vars)
		if err != nil || res == nil {
			return err
		}
		var conn struct {
			Edges []struct{ Node struct{ Status string } }
		}
		if err := res.Decode(&conn); err != nil {
			return err
		}
		counts := map[string]int{}
		for _, e := range conn.Edges {
			counts[e.Node.Status]++
		}
		return c.Print(counts)
	})
	a.Handle("var rotate", func(c *Ctx) error {
		if len(c.Args) != 1 {
			return fmt.Errorf("usage: var rotate KEY")
		}
		v, err := c.ReadSecret("New value:", "value-stdin")
		if err != nil {
			return err
		}
		project, err := c.RequireValue("project")
		if err != nil {
			return err
		}
		if err := c.Confirm("Rotate " + c.Args[0] + " in " + project + "?"); err != nil {
			return err
		}
		res, err := c.Call("var set", map[string]any{"key": c.Args[0], "value": v, "secret": true})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("order show", func(c *Ctx) error {
		res, err := c.Call("order show", map[string]any{"id": c.Args[0]})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Wrap("var list", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		_, _ = fmt.Fprintln(c.Stderr, "listing variables")
		return next()
	})
	a.Hook("stamp", func(h *HookCtx) error {
		h.Variables["stamp"] = "on"
		return nil
	})
	a.Hook("upper", func(h *HookCtx) error {
		var m map[string]any
		if err := json.Unmarshal(h.Data, &m); err != nil {
			return err
		}
		if o, ok := m["order"].(map[string]any); ok {
			o["number"] = strings.ToUpper(fmt.Sprint(o["number"]))
		}
		b, err := json.Marshal(m)
		h.Data = b
		return err
	})
	a.Format("count", func(w io.Writer, data any) error {
		n := 1
		if l, ok := data.([]any); ok {
			n = len(l)
		}
		_, err := fmt.Fprintf(w, "%d item(s)\n", n)
		return err
	})
}

func customEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, genList(t, shopSDL, custom...))
	e.token = "tok_123"
	e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
	e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"}]}`)
	e.setup = register
	return e
}

func TestCustomAdd(t *testing.T) {
	t.Parallel()
	e := customEnv(t)
	e.fake.on("orders", `{"edges":[{"node":{"id":"1","number":"a","status":"PAID","total":1,"customer":{"id":"c","email":"x","name":"x"},"createdAt":"2026-12-19T09:00:00Z"},"cursor":"1"},{"node":{"id":"2","number":"b","status":"PAID","total":1,"customer":{"id":"c","email":"x","name":"x"},"createdAt":"2026-12-19T09:00:00Z"},"cursor":"2"}],"pageInfo":{"hasNextPage":false,"endCursor":"2"}}`)
	r := e.run("", "order", "summary", "--status", "PAID")
	if r.code != 0 || r.stdout != `{"PAID":2}`+"\n" {
		t.Fatalf("exit %d out %q err %s", r.code, r.stdout, r.stderr)
	}
	reqs := e.fake.requests()
	q := reqs[len(reqs)-1]
	if s, _ := q.Variables["status"].([]any); len(s) != 1 || s[0] != "PAID" {
		t.Fatalf("Call vars %v", q.Variables)
	}
	// Calls run the hooks of generated commands and go through the app's Send.
	if q.Variables["stamp"] != "on" || q.Header.Get("Authorization") != "Bearer tok_123" {
		t.Fatalf("vars %v headers %v", q.Variables, q.Header)
	}
	// --jq applies to Print, and describe lists the custom command.
	if r = e.run("", "order", "summary", "--jq", ".PAID"); strings.TrimSpace(r.stdout) != "2" {
		t.Fatalf("jq %q", r.stdout)
	}
	if r = e.run("", "describe", "--json", "order", "summary"); !strings.Contains(r.stdout, `"kind":"custom"`) {
		t.Fatalf("describe %s", r.stdout)
	}
}

func TestCustomSecretAndConfirm(t *testing.T) {
	t.Parallel()
	e := customEnv(t)
	e.fake.on("setVariable", `{"id":"v","key":"DB","secret":true,"value":"new","note":null,"updatedAt":null}`)
	// No terminal, no --yes: exit 10 after reading the secret, nothing sent.
	r := e.run("s3cr3t-value\n", "var", "rotate", "DB", "--value-stdin")
	if r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	// No --value-stdin and no terminal: exit 2 naming the flag.
	if r = e.run("", "var", "rotate", "DB", "--yes"); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "--value-stdin") {
		t.Fatalf("no stdin flag: exit %d %s", r.code, r.stderr)
	}
	r = e.run("s3cr3t-value\n", "var", "rotate", "DB", "--value-stdin", "--yes")
	if r.code != 0 || strings.Contains(r.stderr, "s3cr3t-value") || !strings.Contains(r.stdout, `"value":"••••••"`) {
		t.Fatalf("exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	reqs := e.fake.requests()
	if v := reqs[len(reqs)-1].Variables; v["value"] != "s3cr3t-value" || v["environmentId"] != "env_11" || v["workspaceId"] != "ws_7" {
		t.Fatalf("vars %v", v)
	}
	// Values a custom command uses get their flags.
	if r = e.run("", "var", "rotate", "DB", "--value-stdin", "--yes", "-p", "other", "--dry-run"); r.code != 0 {
		t.Fatalf("value flags: exit %d %s", r.code, r.stderr)
	}
}

func TestCustomReplaceWrapHookFormat(t *testing.T) {
	t.Parallel()
	e := customEnv(t)
	e.fake.on("order", `{"id":"o_1","number":"abc","status":"PAID","total":1,"customer":{"id":"c","email":"x","name":"x"},"createdAt":"2026-12-19T09:00:00Z"}`)
	e.fake.on("variables", `[{"id":"v_1","key":"A","secret":false,"value":"x","note":null,"updatedAt":null}]`)
	// The replacement runs, calls the original operation, and the after
	// hook changes the data before output.
	r := e.run("", "order", "show", "o_1", "--jq", ".number")
	if r.code != 0 || strings.TrimSpace(r.stdout) != `"ABC"` {
		t.Fatalf("replace: exit %d out %q err %s", r.code, r.stdout, r.stderr)
	}
	if r = e.run("", "order", "get", "o_1"); r.code != commandspec.ExitUsage {
		t.Fatalf("the replaced name still runs: %d", r.code)
	}
	// The wrapper runs around var list; the before hook skips var commands.
	r = e.run("", "var", "list")
	if r.code != 0 || !strings.Contains(r.stderr, "listing variables") || !strings.Contains(r.stdout, `"key":"A"`) {
		t.Fatalf("wrap: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	reqs := e.fake.requests()
	if reqs[len(reqs)-1].Variables["stamp"] != nil {
		t.Fatal("the before hook ran on an excluded command")
	}
	// A Go format.
	if r = e.run("", "var", "list", "-o", "count"); strings.TrimSpace(r.stdout) != "1 item(s)" {
		t.Fatalf("go format %q %s", r.stdout, r.stderr)
	}
	// A failing hook stops the command with exit 1 and its message.
	e.setup = func(a *App) {
		register(a)
		a.Hook("upper", func(*HookCtx) error { return fmt.Errorf("upper failed") })
	}
	if r = e.run("", "order", "show", "o_1"); r.code != commandspec.ExitAPIError || !strings.Contains(r.stderr, "upper failed") {
		t.Fatalf("failing hook: exit %d %s", r.code, r.stderr)
	}
}

func TestCheckBothWays(t *testing.T) {
	t.Parallel()
	list := genList(t, shopSDL, custom...)
	noSend := Options{Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil }}
	New := func(list []byte) *App { return MustMount(appRoot(), decodeList(t, list), noSend) }
	a := New(list)
	register(a)
	if err := a.Check(); err != nil {
		t.Fatalf("all registered: %v", err)
	}
	// Declared but not registered.
	a = New(list)
	register(a)
	delete(a.handlers, "var rotate")
	if err := a.Check(); err == nil || !strings.Contains(err.Error(), "declared but not registered: [add var rotate]") {
		t.Fatalf("missing: %v", err)
	}
	// Registered but not declared.
	a = New(list)
	register(a)
	a.Handle("order export", func(*Ctx) error { return nil })
	a.Hook("nobody", func(*HookCtx) error { return nil })
	if err := a.Check(); err == nil || !strings.Contains(err.Error(), "registered but not declared: [add order export hook nobody]") {
		t.Fatalf("extra: %v", err)
	}
	// Run ends on a mismatch, before doing anything, with one internal
	// error line and exit 1 (TestRegistrationDriftIsOneInternalLine
	// walks every kind of drift).
	var out, errOut strings.Builder
	quiet := noSend
	quiet.Stdout, quiet.Stderr = &out, &errOut
	if code := MustMount(appRoot(), decodeList(t, list), quiet).Run([]string{"--help"}); code != commandspec.ExitAPIError || out.Len() != 0 || !strings.Contains(errOut.String(), `"code":"internal"`) {
		t.Fatalf("Run on a mismatch: exit %d out %q err %q", code, out.String(), errOut.String())
	}
}

func TestPassExit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	for _, tc := range []struct {
		script string
		want   int
	}{{"exit 0", 0}, {"exit 7", 7}, {"kill -TERM $$", 143}} {
		code := 0
		if err := PassExit(exec.Command("sh", "-c", tc.script).Run()); err != nil {
			_, code = (&invocation{}).errorLine(err)
		}
		if code != tc.want {
			t.Fatalf("%s: exit %d, want %d", tc.script, code, tc.want)
		}
	}
	if _, code := (&invocation{}).errorLine(SilentExit(42)); code != 42 {
		t.Fatalf("SilentExit: %d", code)
	}
}

// TestGoMistakesAreInternal: a name the app's Go code got wrong ends with
// code "internal". An argument Ctx.Call did not know was left out of the
// request without a word.
func TestGoMistakesAreInternal(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		handler Handler
		want    string
	}{
		"command":   {func(c *Ctx) error { _, err := c.Call("order nope", nil); return err }, `"order nope" is not a generated command`},
		"argument":  {func(c *Ctx) error { _, err := c.Call("order show", map[string]any{"identifier": "o_1"}); return err }, `order show has no argument "identifier"`},
		"value":     {func(c *Ctx) error { _, err := c.RequireValue("nope"); return err }, `no value "nope"`},
		"Ctx.Value": {func(c *Ctx) error { _, _, err := c.Value("nope"); return err }, `no value "nope"`},
	} {
		e := customEnv(t)
		e.setup = func(a *App) {
			register(a)
			a.Handle("var rotate", tc.handler)
		}
		r := e.run("", "var", "rotate", "K")
		if r.code != commandspec.ExitAPIError || !strings.Contains(r.stderr, `"code":"internal"`) || !strings.Contains(r.stderr, strings.ReplaceAll(tc.want, `"`, `\"`)) || len(e.fake.requests()) != 0 {
			t.Errorf("%s: exit %d, %d requests, %s", name, r.code, len(e.fake.requests()), r.stderr)
		}
	}
}

// TestCtxValueReportsFailures (regression): Ctx.Value returned "" for a
// value the app's Options.Value failed to give, so a handler read a server
// that was down as "not set". A value nothing gives is still "", "", nil.
func TestCtxValueReportsFailures(t *testing.T) {
	t.Parallel()
	down := Exit(commandspec.ExitUnavailable, commandspec.CodeUnavailable, "the settings service is down")
	e := customEnv(t)
	e.value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
		if name == "workspaceId" {
			return "", false, down
		}
		return "", false, nil
	}
	var got [3]any
	e.setup = func(a *App) {
		register(a)
		a.Handle("var rotate", func(c *Ctx) error {
			_, _, err := c.Value("workspaceId")
			v, src, unsetErr := c.Value("project")
			got = [3]any{v, src, unsetErr}
			return err
		})
	}
	r := e.run("", "var", "rotate", "K")
	if r.code != commandspec.ExitUnavailable || !strings.Contains(r.stderr, "the settings service is down") {
		t.Fatalf("a failing Options.Value: exit %d, %s", r.code, r.stderr)
	}
	if got != [3]any{"", "", nil} {
		t.Fatalf("an unset value: %v", got)
	}
}

// TestWrapperFlags (regression): the flags a wrapped command declares were
// in llms.txt and describe and not on the command; so was the short form of
// a secret.
func TestWrapperFlags(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Mutation { addKey(name: String!, secret: String!): Boolean! } type Query { ping: Boolean }`,
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			c := m.Field("addKey")
			c.Arg("secret").Secret, c.Arg("secret").Short = true, "s"
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Flags: map[string]*commandspec.CustomFlag{"quiet": {Type: commandspec.CustomFlagBool, Short: "q"}}}
			return nil
		}))
	e := newEnv(t, list)
	e.fake.on("addKey", "true")
	quiet := false
	e.setup = func(a *App) {
		a.Wrap("key add", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
			quiet = c.Flags.Bool("quiet")
			return next()
		})
	}
	r := e.run("k1", "key", "add", "--name", "n", "-q", "-s")
	if r.code != 0 || !quiet || e.fake.requests()[0].Variables["secret"] != "k1" {
		t.Fatalf("exit %d, quiet %v, %s", r.code, quiet, r.stderr)
	}
}

// TestCheckParsesPaths: Check names every jq path and template of the list
// that does not parse. Such a path used to fail when its command printed,
// after the request was sent.
func TestCheckParsesPaths(t *testing.T) {
	t.Parallel()
	const bad = ".["
	l := decodeList(t, genList(t, `type Todo { id: ID! } type Query { todos(limit: Int, offset: Int): [Todo!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil })))
	c := l.Commands[0]
	column := []commandspec.Column{{Title: "ID", Path: bad}}
	l.Values = map[string]*commandspec.Value{"team": {Fallback: &commandspec.Fallback{Query: "{todos{id}}", Pick: ".todos[] | select(.id == $nope)"}}}
	l.Arguments = map[string]*commandspec.ListBinding{"teamId": {Resolve: &commandspec.Resolve{Query: "{todos{id}}", Uses: []string{"team"}, Pick: ".todos[] | select(.id == $team) |"}}}
	l.Errors.CodePath = bad
	l.Output.Formats = map[string]*commandspec.Format{
		"wide": {Kind: commandspec.FormatTable, Columns: column, From: bad},
		"env":  {Kind: commandspec.FormatKeyValue, Key: "id", Value: bad},
		"ids":  {Kind: commandspec.FormatLines, Path: bad},
		"line": {Kind: commandspec.FormatTemplate, Text: "{{.id"},
	}
	c.Output = &commandspec.CommandOutput{Columns: column, From: bad, Define: map[string]*commandspec.Format{"mine": {Kind: commandspec.FormatLines, Path: bad}}}
	c.Confirm = &commandspec.Confirm{When: bad}
	c.Paging = &commandspec.PagingSpec{Style: commandspec.PagingOffset, Items: bad, Next: bad, HasNext: bad, TotalPages: bad}
	a := MustMount(appRoot(), l, Options{Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil }})
	err := a.Check()
	if err == nil {
		t.Fatal("nothing found")
	}
	at := "command " + c.Name + ": "
	want := []string{
		"value team: Fallback.Pick: ", "resolver teamId: Pick: ", "Errors.CodePath: ",
		"format wide: column ID: ", "format wide: From: ", "format env: ", "format ids: Path: ", "format line: ",
		at + "Output: column ID: ", at + "Output.From: ", at + "format mine: Path: ", at + "Confirm.When: ",
		at + "Paging.Items: ", at + "Paging.Next: ", at + "Paging.HasNext: ", at + "Paging.TotalPages: ",
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("no %q in\n%v", w, err)
		}
	}
	if n := strings.Count(err.Error(), "\n") + 1; n != len(want) {
		t.Errorf("%d problems for %d faults:\n%v", n, len(want), err)
	}
}
