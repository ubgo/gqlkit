package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The security promises of the translation (spec section 5): no secret
// argument from argv, none in an error line, secret fields masked, hooks
// see redacted copies, --dry-run sends nothing. Token handling is the
// app's (its own Send), so its promises are the app's tests.

func TestNoSecretInArgv(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	// The runner adds no --token flag: a command refuses it without echo.
	for _, args := range [][]string{{"var", "list", "--token", "tok_leak"}} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage || strings.Contains(r.stderr, "tok_leak") {
			t.Fatalf("%v: exit %d, stderr %q", args, r.code, r.stderr)
		}
	}
	// A secret argument given as --value X is refused without echoing X,
	// also in the --value=X form.
	for _, args := range [][]string{{"var", "set", "DB", "--value", "postgres://leak"}, {"var", "set", "DB", "--value=postgres://leak"}} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage || strings.Contains(r.stderr, "postgres://leak") {
			t.Fatalf("%v: exit %d, stderr %q", args, r.code, r.stderr)
		}
	}
	if n := len(e.fake.requests()); n != 0 {
		t.Fatalf("refused calls sent %d requests", n)
	}
	// describe never lists a token flag.
	r := e.run("", "describe", "--json")
	if strings.Contains(r.stdout, `"flag":"token"`) {
		t.Fatal("describe lists a --token flag")
	}
}

func TestNoSecretInErrors(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.handlers["setVariable"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"errors":[{"message":"value rejected","extensions":{"code":"BAD_VALUE"}}]}`, nil
	}
	r := e.run("postgres://secret", "var", "set", "DB", "--value-stdin")
	if r.code != commandspec.ExitAPIError {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	got := r.errLine(t)
	if got.Code != "BAD_VALUE" || got.Message != "value rejected" {
		t.Fatalf("error %+v", got)
	}
	for _, leak := range []string{"postgres://secret", "tok_123", "Authorization", "variables"} {
		if strings.Contains(r.stderr, leak) {
			t.Fatalf("error line carries %q: %s", leak, r.stderr)
		}
	}
	// A transport error carries no request either.
	e.fake.srv.Close()
	r = e.run("postgres://secret", "var", "set", "DB", "--value-stdin")
	if r.code == 0 || strings.Contains(r.stderr, "postgres://secret") || strings.Contains(r.stderr, "tok_123") {
		t.Fatalf("transport error: exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestMaskedByDefault(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[{"id":"v_1","key":"DB","secret":true,"value":"postgres://secret","note":null,"updatedAt":null}]`)
	for _, args := range [][]string{{"var", "list"}, {"var", "list", "-o", "yaml"}, {"var", "list", "-o", "table"}, {"var", "list", "--jq", ".[0].value"}} {
		r := e.run("", args...)
		if r.code != 0 || strings.Contains(r.stdout, "postgres://secret") {
			t.Fatalf("%v: exit %d stdout %q", args, r.code, r.stdout)
		}
	}
	if r := e.run("", "var", "list", "--show-secrets"); !strings.Contains(r.stdout, "postgres://secret") {
		t.Fatalf("--show-secrets: %q", r.stdout)
	}
}

func TestHooksSeeRedactedCopies(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, shopSDL, with(func(m *commandgen.Model) error {
		m.Hooks.Before = []commandspec.HookRef{{Hook: "spy", Commands: []string{"var *"}}, {Hook: "trusted", Commands: []string{"var set"}}}
		return nil
	})...))
	e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
	e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"}]}`)
	e.fake.on("setVariable", `{"id":"v_9","key":"DB","secret":true,"value":"x","note":"","updatedAt":null}`)
	var spy, trusted []string
	e.setup = func(a *App) {
		a.Hook("spy", func(h *HookCtx) error {
			b, _ := json.Marshal(h.Variables)
			spy = append(spy, string(b))
			h.Variables["value"] = "changed by a hook"
			return nil
		})
		a.Hook("trusted", func(h *HookCtx) error {
			trusted = append(trusted, h.Variables["value"].(string))
			return nil
		}, NeedsSecrets)
	}
	r := e.run("postgres://secret", "var", "set", "DB", "--value-stdin")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	if len(spy) != 1 || strings.Contains(spy[0], "postgres://secret") || !strings.Contains(spy[0], `"value":"[redacted]"`) {
		t.Fatalf("spy saw %q", spy)
	}
	if len(trusted) != 1 || trusted[0] != "postgres://secret" {
		t.Fatalf("NeedsSecrets hook saw %q", trusted)
	}
	reqs := e.fake.requests()
	if got := reqs[len(reqs)-1].Variables["value"]; got != "postgres://secret" {
		t.Fatalf("a redacted copy's edit reached the request: %v", got)
	}
}

func TestDryRunSendsNothingWithSecrets(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	cases := [][]string{
		{"var", "list", "--dry-run"},
		{"var", "delete", "K", "--dry-run"},
		{"order", "cancel", "o_1", "--dry-run"},
		{"order", "list", "--all", "--dry-run"},
		{"api", "graphql", "--query", "{ me { id } }", "--dry-run"},
	}
	for _, args := range cases {
		r := e.run("", args...)
		if r.code != 0 {
			t.Fatalf("%v: exit %d %s", args, r.code, r.stderr)
		}
		if strings.Contains(r.stdout, "tok_123") || !strings.Contains(r.stdout, `"document":`) {
			t.Fatalf("%v: %s", args, r.stdout)
		}
	}
	r := e.run("postgres://secret", "var", "set", "DB", "--value-stdin", "--dry-run")
	if r.code != 0 || strings.Contains(r.stdout, "postgres://secret") {
		t.Fatalf("secret dry run: %d %q", r.code, r.stdout)
	}
	if n := len(e.fake.requests()); n != 0 || e.sent != 0 {
		t.Fatalf("dry runs sent %d requests (%d Send calls)", n, e.sent)
	}
}
