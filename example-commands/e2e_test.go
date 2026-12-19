package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"mockapi/graph"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The end-to-end test builds the acme binary and runs it against mockapi
// served in-process on a random port, with a temporary HOME. The token
// comes from ACME_TOKEN (acme's own rule; it has no login command).

const testVersion = "v9.9.9"

// binary is the built acme program, shared by every test.
var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "acme-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "acme")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-ldflags", "-X main.version="+testVersion, "-o", binary, ".")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		_ = os.RemoveAll(dir)
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// mockapi serves the mock GraphQL API at /query, as mockapi's server does.
func mockapi(t *testing.T) string {
	t.Helper()
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}}))
	srv.AddTransport(transport.POST{})
	mux := http.NewServeMux()
	mux.Handle("/query", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.ServeHTTP(w, r.WithContext(graph.WithRequestHeaders(r.Context(), r.Header)))
	}))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts.URL
}

// run is one run of the binary.
type run struct {
	code           int
	stdout, stderr string
}

// shell runs the binary with a private HOME against host.
type shell struct {
	t    *testing.T
	home string
	env  []string
}

func newShell(t *testing.T, host string) *shell {
	home := t.TempDir()
	return &shell{t: t, home: home, env: []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"PATH=" + os.Getenv("PATH"),
		"ACME_HOST=" + host,
		"ACME_TOKEN=tok_e2e",
	}}
}

func (s *shell) run(stdin string, args ...string) run {
	s.t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env, cmd.Dir = s.env, s.home
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		s.t.Fatal(err)
	}
	return run{code: code, stdout: out.String(), stderr: errOut.String()}
}

func (r run) line() string { return strings.TrimSpace(r.stdout) }

func TestEndToEnd(t *testing.T) {
	s := newShell(t, mockapi(t))
	check := func(r run, code int, what string) run {
		t.Helper()
		if r.code != code {
			t.Fatalf("%s: exit %d, want %d\nstdout %s\nstderr %s", what, r.code, code, r.stdout, r.stderr)
		}
		return r
	}

	if r := check(s.run("", "ping"), 0, "ping"); r.line() != `"pong from gqlgenapi"` {
		t.Fatalf("ping %q", r.stdout)
	}
	// acme's Send carries the token from ACME_TOKEN and its client
	// header with the build's version.
	if r := check(s.run("", "request-header", "Authorization"), 0, "auth header"); r.line() != `"Bearer tok_e2e"` {
		t.Fatalf("auth header %q", r.stdout)
	}
	if r := check(s.run("", "request-header", "X-Acme-Client"), 0, "hook header"); r.line() != `"acme-cli/`+testVersion+`"` {
		t.Fatalf("hook header %q", r.stdout)
	}
	if r := check(s.run("", "version"), 0, "version"); !strings.Contains(r.stdout, testVersion) {
		t.Fatalf("version %q", r.stdout)
	}

	// Offset paging: --all streams NDJSON in a pipe; --limit stops early.
	all := strings.Split(check(s.run("", "todo", "list", "--all"), 0, "todo list --all").line(), "\n")
	if len(all) < 2 {
		t.Fatalf("todo list --all: %d items", len(all))
	}
	if n := len(strings.Split(check(s.run("", "todo", "list", "--all", "--limit", "1"), 0, "limit").line(), "\n")); n != 1 {
		t.Fatalf("--limit 1 gave %d items", n)
	}
	open := 0
	for _, l := range all {
		var td struct{ Done bool }
		if err := json.Unmarshal([]byte(l), &td); err != nil {
			t.Fatalf("NDJSON line %q: %v", l, err)
		}
		if !td.Done {
			open++
		}
	}

	// The custom command agrees with the generated one.
	var st struct{ Open, Done int }
	if err := json.Unmarshal([]byte(check(s.run("", "todo", "stats"), 0, "todo stats").stdout), &st); err != nil {
		t.Fatal(err)
	}
	if st.Open != open || st.Open+st.Done != len(all) {
		t.Fatalf("stats %+v, list has %d todos (%d open)", st, len(all), open)
	}

	// A secret argument comes from stdin, never argv.
	if r := check(s.run("hello from stdin\n", "echo", "--message-stdin"), 0, "echo"); r.line() != `"hello from stdin"` {
		t.Fatalf("echo %q", r.stdout)
	}
	if r := check(s.run("", "echo", "--message", "in argv"), commandspec.ExitUsage, "echo argv"); strings.Contains(r.stderr, "in argv") {
		t.Fatal("the refused secret was echoed")
	}

	// Error exits: a mapped code (segment NOT_FOUND gives 5) and the
	// default; one JSON line on stderr.
	r := check(s.run("", "fail", "--code", "todo.NOT_FOUND", "--message", "no such todo"), commandspec.ExitNotFound, "fail not found")
	var e struct {
		Code, Message string
		Exit          int
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.stderr)), &e); err != nil || e.Code != "todo.NOT_FOUND" || e.Message != "no such todo" || e.Exit != commandspec.ExitNotFound {
		t.Fatalf("error line %q", r.stderr)
	}
	check(s.run("", "fail"), commandspec.ExitAPIError, "fail")

	// Confirmations: exit 10 without --yes, nothing changed; --dry-run
	// sends nothing.
	check(s.run("", "todo", "delete", "1"), commandspec.ExitConfirmationRequired, "delete without --yes")
	check(s.run("", "todo", "create", "--text", "dry", "--user-id", "1", "--dry-run"), 0, "create --dry-run")
	if n := len(strings.Split(check(s.run("", "todo", "list", "--all"), 0, "list").line(), "\n")); n != len(all) {
		t.Fatalf("todo count changed to %d without a real call", n)
	}
	if r := check(s.run("", "todo", "delete", "1", "--yes"), 0, "delete --yes"); r.line() != "true" {
		t.Fatalf("delete %q", r.stdout)
	}

	// Agents: describe and llms.txt.
	if r := check(s.run("", "describe", "--json", "todo", "stats"), 0, "describe"); !strings.Contains(r.stdout, `"kind":"custom"`) {
		t.Fatalf("describe %s", r.stdout)
	}
	want, _ := os.ReadFile("llms.txt")
	if r := check(s.run("", "describe", "--llms"), 0, "llms"); r.stdout != string(want) {
		t.Fatal("describe --llms differs from llms.txt")
	}
}

// TestCommandListFresh fails when commands.gen.json or llms.txt is stale:
// regenerate with `task example-commands:generate`.
func TestCommandListFresh(t *testing.T) {
	var head struct {
		Generator string `json:"generator"`
	}
	if err := json.Unmarshal(list, &head); err != nil {
		t.Fatal(err)
	}
	out, err := commandgen.FromFiles(commandspec.DefaultConfigFile, nil, head.Generator)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range out.Files {
		have, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(have, want) {
			t.Fatalf("%s is stale: run `task example-commands:generate`", name)
		}
	}
}

// TestRegistrations runs the start-up check: every custom command and hook
// the config declares is registered in Go, and nothing else is.
func TestRegistrations(t *testing.T) {
	if err := newApp(func(string) string { return "" }, commands.Options{}).Check(); err != nil {
		t.Fatal(err)
	}
}
