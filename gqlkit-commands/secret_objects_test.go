package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// keysSDL: a sign-in whose input holds a password, a connect whose input
// holds credentials in a nested object, and a configure that takes a JSON
// scalar.
const keysSDL = `
scalar JSON
input Login { user: String! password: String! }
input Creds { token: String! }
input Connect { name: String! creds: Creds! }
type Session { id: ID! }
type Query { session: Session }
type Mutation { signIn(input: Login!): Session! connect(input: Connect!): Session! configure(settings: JSON!): Session! }
`

// keysEnv is the keys app; edit marks what is secret.
func keysEnv(t *testing.T, edit func(m *commandgen.Model) error) *env {
	t.Helper()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, Scalars: map[string]string{"JSON": commandspec.ArgJSON}}
	e := newEnv(t, genListWith(t, keysSDL, cfg, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
		for field, name := range map[string]string{"signIn": "sign-in", "connect": "connect", "configure": "configure"} {
			if err := m.Rename(field, name); err != nil {
				return err
			}
		}
		return edit(m)
	}), commandgen.Hook(func(m *commandgen.Model) error {
		for _, f := range []string{"signIn", "connect", "configure"} {
			m.Field(f).Confirm = &commandspec.Confirm{Message: "Send {" + m.Field(f).Args[len(m.Field(f).Args)-1].Var + "}?"}
		}
		return nil
	})))
	e.fake.on("signIn", `{"id":"s1"}`)
	e.fake.on("connect", `{"id":"s1"}`)
	e.fake.on("configure", `{"id":"s1"}`)
	return e
}

// refusedQuietly runs and fails when the secret shows anywhere or the run is
// not refused with exit 2 before sending.
func refusedQuietly(t *testing.T, e *env, stdin string, args ...string) result {
	t.Helper()
	sent := len(e.fake.requests())
	r := e.run(stdin, args...)
	if r.code != commandspec.ExitUsage || len(e.fake.requests()) != sent {
		t.Errorf("%v: exit %d, sent %d: %s", args, r.code, len(e.fake.requests())-sent, r.stderr)
	}
	if strings.Contains(r.stdout+r.stderr, secretText) {
		t.Errorf("%v: the secret was echoed: %s%s", args, r.stdout, r.stderr)
	}
	return r
}

// TestSecretObjectNeverInArgv (G1): a JSON or input-object argument marked
// secret is read only from --<flag>-stdin (or a no-echo prompt): given on
// the command line it is refused with exit 2 and not echoed; it is
// [redacted] in --dry-run, its confirmation and a hook's copy, and sent as
// given. An input object whose field is secret refuses its JSON inline.
// v0.1.2 refused Secret on anything but a string, so --input-json put the
// password in argv and --dry-run printed it.
func TestSecretObjectNeverInArgv(t *testing.T) {
	t.Parallel()
	login := `{"user":"alice","password":"hunter2"}`
	// hook registers the audit hook; what it saw of the last variable
	// lands in saw.
	hook := func(saw *any) func(a *App) {
		return func(a *App) {
			a.Hook("audit", func(h *HookCtx) error {
				for _, v := range h.Variables {
					*saw = v
				}
				return nil
			})
		}
	}

	t.Run("whole object", func(t *testing.T) {
		t.Parallel()
		e := keysEnv(t, func(m *commandgen.Model) error { m.Field("signIn").Whole("input").Secret = true; return nil })
		var saw any
		e.setup = hook(&saw)
		r := refusedQuietly(t, e, "", "sign-in", "--input-json", login, "--yes")
		if !strings.Contains(r.stderr, "--input-json is secret and cannot be given on the command line; use --input-json-stdin") {
			t.Errorf("the refusal does not name --input-json-stdin: %s", r.stderr)
		}
		// Its field flags would put the fields in argv: there are none.
		refusedQuietly(t, e, "", "sign-in", "--user", "alice", "--yes")
		// Missing fields of the object are named, never its value.
		r = refusedQuietly(t, e, `{"user":"alice","note":"hunter2"}`, "sign-in", "--input-json-stdin", "--yes")
		if !strings.Contains(r.stderr, "input.password") {
			t.Errorf("the missing field is not named: %s", r.stderr)
		}
		refusedQuietly(t, e, `{"user":"hunter2"`, "sign-in", "--input-json-stdin", "--yes")
		r = e.run(login, "sign-in", "--input-json-stdin", "--dry-run")
		if r.code != 0 || strings.Contains(r.stdout, secretText) || !strings.Contains(r.stdout, `"input":"[redacted]"`) || !strings.Contains(r.stdout, "Send [redacted]?") {
			t.Errorf("dry run: exit %d\n%s%s", r.code, r.stdout, r.stderr)
		}
		if r = e.run(login, "sign-in", "--input-json-stdin", "--yes"); r.code != 0 {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
		reqs := e.fake.requests()
		if in := reqs[len(reqs)-1].Variables["input"].(map[string]any); in["password"] != secretText || in["user"] != "alice" {
			t.Errorf("sent %v", in)
		}
		if saw != redacted {
			t.Errorf("the hook saw %v", saw)
		}
		help := e.run("", "sign-in", "--help").stdout
		if !strings.Contains(help, "--input-json-stdin") || strings.Contains(help, "--user") || strings.Contains(help, "--input-json string") {
			t.Errorf("help:\n%s", help)
		}
		if js := e.run("", "describe", "--json").stdout; !strings.Contains(js, `"flag":"input-json-stdin"`) {
			t.Errorf("describe --json does not give --input-json-stdin:\n%s", js)
		}
	})

	t.Run("json scalar", func(t *testing.T) {
		t.Parallel()
		e := keysEnv(t, func(m *commandgen.Model) error { m.Field("configure").Arg("settings").Secret = true; return nil })
		var saw any
		e.setup = hook(&saw)
		refusedQuietly(t, e, "", "configure", "--settings", `{"key":"hunter2"}`, "--yes")
		r := e.run(`{"key":"hunter2"}`, "configure", "--settings-stdin", "--dry-run")
		if r.code != 0 || strings.Contains(r.stdout, secretText) {
			t.Errorf("dry run: exit %d\n%s%s", r.code, r.stdout, r.stderr)
		}
		if r = e.run(`{"key":"hunter2"}`, "configure", "--settings-stdin", "--yes"); r.code != 0 {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
		reqs := e.fake.requests()
		if s := reqs[len(reqs)-1].Variables["settings"].(map[string]any); s["key"] != secretText {
			t.Errorf("sent %v", s)
		}
		if saw != redacted {
			t.Errorf("the hook saw %v", saw)
		}
	})

	t.Run("secret field", func(t *testing.T) {
		t.Parallel()
		e := keysEnv(t, func(m *commandgen.Model) error { m.Field("signIn").Arg("input.password").Secret = true; return nil })
		var saw any
		e.setup = hook(&saw)
		r := refusedQuietly(t, e, "", "sign-in", "--input-json", login, "--yes")
		if !strings.Contains(r.stderr, "holds the secret input.password and cannot be given inline") {
			t.Errorf("the refusal does not name the secret field: %s", r.stderr)
		}
		r = e.run(login, "sign-in", "--input-json", "-", "--dry-run")
		if r.code != 0 || strings.Contains(r.stdout, secretText) {
			t.Errorf("dry run from stdin: exit %d\n%s%s", r.code, r.stdout, r.stderr)
		}
		if r = e.run(login, "sign-in", "--input-json", "-", "--yes"); r.code != 0 {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
		if r = e.run("hunter2\n", "sign-in", "--user", "alice", "--password-stdin", "--yes"); r.code != 0 {
			t.Fatalf("field flags: exit %d %s", r.code, r.stderr)
		}
		// The JSON without the secret, which comes from its own stdin
		// flag, is fine inline (the combination matrix found it refused).
		if r = e.run("hunter2\n", "sign-in", "--input-json", `{"user":"alice"}`, "--password-stdin", "--yes"); r.code != 0 {
			t.Fatalf("inline JSON without the secret: exit %d %s", r.code, r.stderr)
		}
		reqs := e.fake.requests()
		if in := reqs[len(reqs)-1].Variables["input"].(map[string]any); in["user"] != "alice" || in["password"] != "hunter2" {
			t.Errorf("sent %v", in)
		}
		// A secret field anywhere in the inline JSON, even null, is refused.
		refusedQuietly(t, e, "", "sign-in", "--input-json", `{"user":"alice","password":null}`, "--yes")
	})
}
