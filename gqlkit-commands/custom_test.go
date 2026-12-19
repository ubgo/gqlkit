package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// customConfig adds custom commands, a wrapper, hooks and a Go format to
// the shop config.
var customConfig = strings.Replace(shopConfig, `"secrets": {`, `"custom": {
    "order summary": { "mode": "add", "summary": "Count orders by status", "args": { "flags": { "status": { "type": "strings", "doc": "only these statuses" } } } },
    "var rotate": { "mode": "add", "summary": "Set a secret variable to a new value", "uses": ["project", "environment"],
      "args": { "positional": ["KEY"], "flags": { "value-stdin": { "type": "bool", "doc": "read the value from stdin" } } } },
    "order show": { "mode": "replace", "replaces": "order", "args": { "positional": ["ID"] } },
    "var list wrapper": { "mode": "wrap", "wraps": "var list" }
  },
  "hooks": {
    "before": [{ "hook": "stamp", "commands": ["*", "!var *"] }],
    "after": [{ "hook": "upper", "commands": ["order show"] }]
  },
  "secrets": {`, 1)

func init() {
	customConfig = strings.Replace(customConfig, `"emails": { "kind": "lines", "path": ".customer.email" }`, `"emails": { "kind": "lines", "path": ".customer.email" }, "count": { "kind": "go" }`, 1)
}

// register wires every Go piece customConfig declares.
func register(a *App) {
	a.Add("order summary", func(c *Ctx) error {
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
	a.Add("var rotate", func(c *Ctx) error {
		if len(c.Args) != 1 {
			return fmt.Errorf("usage: var rotate KEY")
		}
		if !c.SignedIn() {
			return Exit(commandspec.ExitUnauthenticated, "unauthenticated", "not signed in")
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
	a.Replace("order show", func(c *Ctx) error {
		res, err := c.Call("order show", map[string]any{"id": c.Args[0]})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Wrap("var list", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		fmt.Fprintln(c.Stderr, "listing variables")
		return next()
	})
	a.Hook("stamp", func(h *HookCtx) error {
		h.Headers.Set("X-Acme-Stamp", "on")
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
	e := newEnv(t, genList(t, shopSDL, customConfig))
	e.login("tok_123", map[string]string{"workspaceId": "ws_7"})
	if err := os.WriteFile(filepath.Join(e.cwd, "acme.json"), []byte(`{"project":"shop-api"}`), 0o644); err != nil {
		t.Fatal(err)
	}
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
	// Calls run the hooks and auth of generated commands.
	if q.Header.Get("X-Acme-Stamp") != "on" || q.Header.Get("Authorization") != "Bearer tok_123" {
		t.Fatalf("headers %v", q.Header)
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
	r = e.run("s3cr3t-value\n", "var", "rotate", "DB", "--value-stdin", "--yes", "--trace")
	if r.code != 0 || strings.Contains(r.stderr, "s3cr3t-value") || !strings.Contains(r.stdout, `"value":"••••••"`) {
		t.Fatalf("exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	reqs := e.fake.requests()
	if v := reqs[len(reqs)-1].Variables; v["value"] != "s3cr3t-value" || v["environmentId"] != "env_11" || v["workspaceId"] != "ws_7" {
		t.Fatalf("vars %v", v)
	}
	// SignedIn: without a login the command stops before reading anything.
	e2 := newEnv(t, genList(t, shopSDL, customConfig))
	e2.setup = register
	if r = e2.run("x\n", "var", "rotate", "DB", "--value-stdin"); r.code != commandspec.ExitUnauthenticated || len(e2.fake.requests()) != 0 {
		t.Fatalf("signed out: exit %d %s", r.code, r.stderr)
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
	if reqs[len(reqs)-1].Header.Get("X-Acme-Stamp") != "" {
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
	list := genList(t, shopSDL, customConfig)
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
	a.Add("order export", func(*Ctx) error { return nil })
	a.Hook("nobody", func(*HookCtx) error { return nil })
	if err := a.Check(); err == nil || !strings.Contains(err.Error(), "registered but not declared: [add order export hook nobody]") {
		t.Fatalf("extra: %v", err)
	}
	// Run panics on a mismatch, before doing anything.
	defer func() {
		if recover() == nil {
			t.Fatal("Run did not panic")
		}
	}()
	New(list).Run([]string{"--help"})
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
			_, code = toError(err)
		}
		if code != tc.want {
			t.Fatalf("%s: exit %d, want %d", tc.script, code, tc.want)
		}
	}
	if _, code := toError(SilentExit(42)); code != 42 {
		t.Fatalf("SilentExit: %d", code)
	}
}
