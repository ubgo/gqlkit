package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"tryit"

	"examples/commands/custom/cmdlist"
	"examples/commands/custom/fakeapi"
)

// The tests run the app in-process against the fake API on a random port:
// Options.Stdin, Stdout, Stderr, Terminal and Now stand for the process's
// streams, terminal detection and clock.

// fixedNow is the clock the tests give the app.
var fixedNow = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

// session is one fake API and the environment the app sees.
type session struct {
	api *fakeapi.Server
	url string
}

func newSession(t *testing.T) *session {
	t.Helper()
	api := fakeapi.New()
	return &session{api: api, url: serve(t, api)}
}

func serve(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// call is one run of the app: its environment, stdin, whether stdin is a
// terminal, and its arguments.
type call struct {
	env      map[string]string
	stdin    string
	terminal bool
	args     []string
}

// run gives what the app printed, stdout and stderr in the order written, and
// its exit code.
// ds:def id=custom-session-run-4s8qpt7y
func (s *session) run(c call) (string, int) {
	var out bytes.Buffer
	getenv := func(k string) string {
		if k == envHost {
			return s.url
		}
		return c.env[k]
	}
	app := newApp(getenv, commands.Options{
		Stdin:    strings.NewReader(c.stdin),
		Stdout:   &out,
		Stderr:   &out,
		Terminal: &commands.Terminal{In: c.terminal, Out: c.terminal, Err: c.terminal},
		Now:      func() time.Time { return fixedNow },
	})
	code := app.Execute(c.args)
	return out.String(), code
}

// check runs every command of a page, each on a fresh fake and in a pipe.
func check(t *testing.T, page string, least int) {
	t.Helper()
	tryit.Page{Path: page, Run: func(t *testing.T, r tryit.Run) (string, int, bool) {
		if r.Args[0] != "widgets" {
			t.Fatalf("%s: the test cannot run %q", r, r.Args[0])
		}
		c := call{env: map[string]string{}, args: r.Args[1:]}
		for _, kv := range r.Env {
			name, value, _ := strings.Cut(kv, "=")
			c.env[name] = value
		}
		if r.Stdin != nil {
			c.stdin = *r.Stdin
		}
		out, code := newSession(t).run(c)
		return out, code, false
	}}.Check(t, least)
}

func TestFillsPage(t *testing.T) { check(t, "../../../docs/commands/fills.md", 6) }

func TestFlagsPage(t *testing.T) { check(t, "../../../docs/commands/flags.md", 1) }

func TestRunnerPage(t *testing.T) { check(t, "../../../docs/commands/runner.md", 8) }

// TestLookupsAreSentOncePerRun: the project needs the workspace too, and the
// key's workspace is asked for once.
func TestLookupsAreSentOncePerRun(t *testing.T) {
	s := newSession(t)
	if out, code := s.run(call{args: []string{"widget", "list"}}); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var fields []string
	for _, req := range s.api.Requests() {
		fields = append(fields, req.Field)
	}
	if got := strings.Join(fields, ","); got != "currentAccessKey,projectBySlug,widgets" {
		t.Fatalf("requests: %s", got)
	}
}

// TestDryRunSendsNothing: no command sends a request on a dry run, the ones
// written in Go included.
func TestDryRunSendsNothing(t *testing.T) {
	for _, line := range []string{"widget list", "widget paint w2 blue", "widget delete w3", "widget rotate-key w1 --key-stdin --yes"} {
		s := newSession(t)
		out, code := s.run(call{stdin: "new-key", args: append(strings.Fields(line), "--dry-run")})
		if code != 0 || len(s.api.Requests()) != 0 || strings.Contains(out, "deleted") {
			t.Errorf("%s: exit %d, %d requests: %s", line, code, len(s.api.Requests()), out)
		}
	}
}

// TestAnAnswerWithErrors: a key the server did not set is not "rotated".
func TestAnAnswerWithErrors(t *testing.T) {
	s := &session{url: serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"setWidgetKey":false},"errors":[{"message":"key store is read-only","extensions":{"code":"STORE_READ_ONLY"}}]}`)
	}))}
	out, code := s.run(call{env: map[string]string{envWorkspace: "ws_acme"}, stdin: "new-key", args: []string{"widget", "rotate-key", "w1", "--key-stdin", "--yes"}})
	if code != commands.ExitPartial || strings.Contains(out, "rotatedAt") || !strings.Contains(out, "STORE_READ_ONLY") {
		t.Errorf("exit %d: %s", code, out)
	}
}

// TestPromptsOnATerminal: on a terminal rotate-key asks for the key and then
// for a yes.
func TestPromptsOnATerminal(t *testing.T) {
	s := newSession(t)
	out, code := s.run(call{terminal: true, stdin: "new-key\ny\n", args: []string{"widget", "rotate-key", "w1"}})
	for _, want := range []string{"New key:", "Rotate the key of widget w1?", `"rotatedAt": "2026-01-02T03:04:05Z"`} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("exit %d, no %q in %s", code, want, out)
		}
	}
	reqs := s.api.Requests()
	if last := reqs[len(reqs)-1]; last.Field != "setWidgetKey" || last.Variables["key"] != "new-key" {
		t.Errorf("last request: %+v", last)
	}
}

// TestAnAgentSeesNoSecret: with WIDGETS_AGENT=1 no command prints the key,
// --show-secrets or not.
func TestAnAgentSeesNoSecret(t *testing.T) {
	for _, line := range []string{"widget key w1", "widget env w1", "api graphql --show-secrets --query {widgetKey(workspaceId:\"ws_acme\",id:\"w1\"){key}}"} {
		for _, agent := range []bool{false, true} {
			env := map[string]string{}
			if agent {
				env[envAgent] = "1"
			}
			out, code := newSession(t).run(call{env: env, args: strings.Fields(line)})
			if code != 0 || strings.Contains(out, "key-of-w1") == agent {
				t.Errorf("%s, agent %t: exit %d: %s", line, agent, code, out)
			}
		}
	}
}

// TestClashFailsAtMount: a flag of the app's root that a command has too is
// refused when the app starts, naming both.
func TestClashFailsAtMount(t *testing.T) {
	if _, err := cmdlist.Mount(&cobra.Command{Use: "widgets"}, cmdlist.Code{}, commands.Options{Send: commands.HTTPSender("http://127.0.0.1:1", nil)}); err == nil || !strings.Contains(err.Error(), "WorkspaceID") {
		t.Errorf("Mount took a Code without functions: %v", err)
	}
	a := &app{getenv: func(string) string { return "" }}
	root := &cobra.Command{Use: "widgets"}
	root.PersistentFlags().String("workspace", "", "")
	root.PersistentFlags().String("project", "", "")
	root.PersistentFlags().String("color", "", "")
	_, err := cmdlist.Mount(root, a.code(), commands.Options{Send: a.send})
	if err == nil || !strings.Contains(err.Error(), "widget paint: --color clashes with a flag of the app") {
		t.Errorf("Mount took a flag --color of the root: %v", err)
	}
}
