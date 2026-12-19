package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/store"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Security promises S1–S11 (spec section 5), one named test each.

// fileStoreEnv is a shop env whose logins are kept in the 0600 file.
func fileStoreEnv(t *testing.T) (*env, string) {
	t.Helper()
	cfg := strings.Replace(shopConfig, `"auth": {`, `"auth": { "store": "file",`, 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	st := &store.Store{Dir: e.cfgDir, Mode: commandspec.StoreFile, Service: "acme"}
	if _, err := st.SetToken("default", e.fake.srv.URL, "tok_file"); err != nil {
		t.Fatal(err)
	}
	p, _ := st.LoadProfiles()
	p.Profiles["default"] = map[string]string{"host": e.fake.srv.URL, "workspaceId": "ws_7"}
	if err := st.SaveProfiles(p); err != nil {
		t.Fatal(err)
	}
	e.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	return e, filepath.Join(e.cfgDir, store.CredentialsFile)
}

func TestS1NoSecretInArgv(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	// No --token flag exists anywhere: the root and every command refuse it.
	for _, args := range [][]string{{"--token", "tok_leak", "var", "list"}, {"var", "list", "--token", "tok_leak"}, {"login", "--token", "tok_leak"}} {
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

func TestS2NoSecretInLogs(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("setVariable", `{"id":"v_9","key":"DB","secret":true,"value":"postgres://secret","note":"","updatedAt":null}`)
	e.fake.on("exportEnvironment", `{"project":"shop-api","environment":"dev","values":[{"key":"DB","value":"postgres://secret"}]}`)
	// --verbose: method, URL, status, size, timing; no document, no token.
	r := e.run("postgres://secret", "var", "set", "DB", "--value-stdin", "--verbose")
	if r.code != 0 || !strings.Contains(r.stderr, "POST "+e.fake.srv.URL) {
		t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
	}
	for _, leak := range []string{"postgres://secret", "tok_123", "mutation"} {
		if strings.Contains(r.stderr, leak) {
			t.Fatalf("--verbose prints %q: %s", leak, r.stderr)
		}
	}
	// --trace: the document and variables, the secret and the auth header redacted.
	r = e.run("postgres://secret", "var", "set", "DB", "--value-stdin", "--trace")
	if r.code != 0 || !strings.Contains(r.stderr, "setVariable") || !strings.Contains(r.stderr, "[redacted]") {
		t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
	}
	if strings.Contains(r.stderr, "postgres://secret") || strings.Contains(r.stderr, "tok_123") {
		t.Fatalf("--trace leaks: %s", r.stderr)
	}
	// A sensitive command never prints its answer body in a trace.
	r = e.run("", "export", "--trace")
	if r.code != 0 || strings.Contains(r.stderr, "postgres://secret") {
		t.Fatalf("sensitive trace: exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestS3NoSecretInErrors(t *testing.T) {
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
	e.vars["ACME_HOST"] = "http://127.0.0.1:1"
	r = e.run("postgres://secret", "var", "set", "DB", "--value-stdin")
	if r.code == 0 || strings.Contains(r.stderr, "postgres://secret") || strings.Contains(r.stderr, "tok_123") {
		t.Fatalf("transport error: exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestS4NoTokenInProjectFile(t *testing.T) {
	t.Parallel()
	for _, key := range commandspec.DefaultDenyKeys {
		e := shopEnv(t)
		body := `{"project":"shop-api","` + key + `":"tok_in_file"}`
		if err := os.WriteFile(filepath.Join(e.cwd, "acme.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		r := e.run("", "var", "list")
		if r.code != commandspec.ExitUsage || strings.Contains(r.stderr, "tok_in_file") {
			t.Fatalf("%s: exit %d, stderr %q", key, r.code, r.stderr)
		}
		if n := len(e.fake.requests()); n != 0 {
			t.Fatalf("%s: sent %d requests", key, n)
		}
	}
}

func TestS5CredentialsFilePrivate(t *testing.T) {
	t.Parallel()
	if os.PathSeparator == '\\' {
		t.Skip("the mode check is skipped on Windows (spec Q9)")
	}
	e, creds := fileStoreEnv(t)
	// The store wrote 0600 files in a 0700 folder.
	for _, p := range []string{creds, filepath.Join(e.cfgDir, store.ProfilesFile)} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: mode %v err %v", p, fi.Mode(), err)
		}
	}
	if fi, _ := os.Stat(e.cfgDir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("config dir mode %v", fi.Mode())
	}
	r := e.run("", "whoami")
	if r.code != 0 {
		t.Fatalf("whoami: %d %s", r.code, r.stderr)
	}
	// A wider mode is refused with exit 3, the path and the fix.
	if err := os.Chmod(creds, 0o644); err != nil {
		t.Fatal(err)
	}
	r = e.run("", "whoami")
	if r.code != commandspec.ExitUnauthenticated || !strings.Contains(r.errLine(t).Message, "chmod 600 "+creds) {
		t.Fatalf("0644: exit %d, stderr %q", r.code, r.stderr)
	}
	if strings.Contains(r.stderr, "tok_file") {
		t.Fatal("the refusal prints the token")
	}
	// A symlink is refused even when it points at a 0600 file.
	real := filepath.Join(e.home, "elsewhere.json")
	if err := os.WriteFile(real, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(creds)
	if err := os.Symlink(real, creds); err != nil {
		t.Fatal(err)
	}
	r = e.run("", "whoami")
	if r.code != commandspec.ExitUnauthenticated || !strings.Contains(r.stderr, "symlink") {
		t.Fatalf("symlink: exit %d, stderr %q", r.code, r.stderr)
	}
	// A wide profiles file is refused too.
	_ = os.Remove(creds)
	if err := os.Chmod(filepath.Join(e.cfgDir, store.ProfilesFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if r = e.run("", "whoami"); r.code != commandspec.ExitUnauthenticated {
		t.Fatalf("wide profiles: exit %d, stderr %q", r.code, r.stderr)
	}
	if n := len(e.fake.requests()); n != 1 {
		t.Fatalf("refused runs sent requests: %d", n)
	}
}

// brokenKeyring is a machine with no usable keychain.
type brokenKeyring struct{}

func (brokenKeyring) Get(string, string) (string, error) { return "", errors.New("no keychain") }
func (brokenKeyring) Set(string, string, string) error   { return errors.New("no keychain") }
func (brokenKeyring) Delete(string, string) error        { return errors.New("no keychain") }

func TestS6KeychainFirst(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	e.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	r := e.run("tok_new\n", "login", "--token-stdin")
	if r.code != 0 {
		t.Fatalf("login: %d %s", r.code, r.stderr)
	}
	if tok, _ := e.keyring.Get("acme", store.Account("default", e.fake.srv.URL)); tok != "tok_new" {
		t.Fatalf("keychain holds %q", tok)
	}
	if _, err := os.Stat(filepath.Join(e.cfgDir, store.CredentialsFile)); !os.IsNotExist(err) {
		t.Fatalf("credentials file written although the keychain works: %v", err)
	}
	// No keychain: the 0600 file is the fallback.
	e2 := newEnv(t, genList(t, shopSDL, shopConfig))
	e2.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	e2.setup = func(a *App) { a.keyring = brokenKeyring{} }
	if r = e2.run("tok_new\n", "login", "--token-stdin"); r.code != 0 {
		t.Fatalf("login without keychain: %d %s", r.code, r.stderr)
	}
	fi, err := os.Stat(filepath.Join(e2.cfgDir, store.CredentialsFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("fallback file: %v %v", fi, err)
	}
	if r = e2.run("", "whoami"); r.code != 0 {
		t.Fatalf("whoami from file: %d %s", r.code, r.stderr)
	}
}

func TestS7NoClearTextToken(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.vars["ACME_HOST"] = "http://api.example.com"
	r := e.run("", "var", "list")
	if r.code != commandspec.ExitUsage || !strings.Contains(r.errLine(t).Message, "refusing plain http to api.example.com") {
		t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
	}
	// Login refuses too, before reading or sending a token.
	if r = e.run("tok_x\n", "login", "--token-stdin"); r.code != commandspec.ExitUsage {
		t.Fatalf("login over http: exit %d %s", r.code, r.stderr)
	}
	if n := len(e.fake.requests()); n != 0 {
		t.Fatalf("sent %d requests", n)
	}
}

func TestS8MaskedByDefault(t *testing.T) {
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

func TestS9HooksSeeRedactedCopies(t *testing.T) {
	t.Parallel()
	cfg := strings.Replace(shopConfig, `"secrets": {`, `"hooks": { "before": [{ "hook": "spy", "commands": ["var *"] }, { "hook": "trusted", "commands": ["var set"] }] }, "secrets": {`, 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	e.login("tok_123", map[string]string{"workspaceId": "ws_7"})
	if err := os.WriteFile(filepath.Join(e.cwd, "acme.json"), []byte(`{"project":"shop-api"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"}]}`)
	e.fake.on("setVariable", `{"id":"v_9","key":"DB","secret":true,"value":"x","note":"","updatedAt":null}`)
	var spy, trusted []string
	e.setup = func(a *App) {
		a.Hook("spy", func(h *HookCtx) error {
			b, _ := json.Marshal(h.Variables)
			spy = append(spy, string(b), h.Headers.Get("Authorization"))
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
	if len(spy) != 2 || strings.Contains(spy[0], "postgres://secret") || !strings.Contains(spy[0], `"value":"[redacted]"`) || spy[1] != "" {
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

func TestS10EnvShadowingVisible(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	e.vars["ACME_TOKEN"] = "tok_env"
	r := e.run("", "whoami", "--profile", "default")
	if r.code != 0 || !strings.Contains(r.stderr, "using ACME_TOKEN; --profile ignored") || strings.Contains(r.stderr, "tok_env") {
		t.Fatalf("exit %d stderr %q", r.code, r.stderr)
	}
	reqs := e.fake.requests()
	if h := reqs[len(reqs)-1].Header.Get("Authorization"); h != "Bearer tok_env" {
		t.Fatalf("auth header %q", h)
	}
	// Without --profile there is nothing to shadow and no note.
	if r = e.run("", "whoami"); strings.Contains(r.stderr, "ignored") {
		t.Fatalf("note without --profile: %q", r.stderr)
	}
}

func TestS11DryRunSendsNothing(t *testing.T) {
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
		if strings.Contains(r.stdout, "tok_123") || !strings.Contains(r.stdout, "[redacted]") {
			t.Fatalf("%v: %s", args, r.stdout)
		}
	}
	r := e.run("postgres://secret", "var", "set", "DB", "--value-stdin", "--dry-run")
	if r.code != 0 || strings.Contains(r.stdout, "postgres://secret") {
		t.Fatalf("secret dry run: %d %q", r.code, r.stdout)
	}
	if n := len(e.fake.requests()); n != 0 {
		t.Fatalf("dry runs sent %d requests", n)
	}
}

func TestStoreOverrideFromEnv(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	e.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	e.vars["ACME_STORE"] = "file"
	if r := e.run("tok_new\n", "login", "--token-stdin"); r.code != 0 {
		t.Fatalf("login: %d %s", r.code, r.stderr)
	}
	if len(e.keyring.m) != 0 {
		t.Fatal("ACME_STORE=file still wrote to the keychain")
	}
	if fi, err := os.Stat(filepath.Join(e.cfgDir, store.CredentialsFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("credentials file: %v %v", fi, err)
	}
	if r := e.run("", "whoami"); r.code != 0 {
		t.Fatalf("whoami: %d %s", r.code, r.stderr)
	}
}
