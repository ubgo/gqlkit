package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"tryit"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The guide tests run every command the agents page and the walkthrough
// show, as an agent runs acme (stdout piped, ACME_TOKEN set), each page on
// a fresh mockapi in page order, and compare the page's output with the
// real one. A tagged block needs a server or a signal of its own and has
// a test of its own below.

// Pages whose transcripts acme backs.
const (
	agentsPage      = "../../../docs/commands/agents.md"
	inputPage       = "../../../docs/commands/input.md"
	walkthroughPage = "../../../docs/commands/example-walkthrough.md"
	// readmePage's command-line section is a terminal: stdout and
	// stderr are one unless the command pipes or redirects them.
	readmePage = "../../../README.md"
)

// Tags of the blocks that run in a setting of their own.
const (
	tagWrongEndpoint = "wrong-endpoint"
	tagInterrupted   = "interrupted"
)

// exitWrongEndpoint is the app exit code gen/main.go gives HTTP 404.
const exitWrongEndpoint = 70

// pageToken is the token the pages say is set.
const pageToken = "tok_demo"

// appName is the program a transcript runs; "./acme" is the same.
const appName = "acme"

// pageRuns reads the transcripts tagged tag from page.
func pageRuns(t *testing.T, page, tag string) []tryit.Run {
	t.Helper()
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(b), tag)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatalf("%s has no transcript tagged %q", page, tag)
	}
	return runs
}

// runInProcess runs one transcript command with acme's own newApp, piped:
// no terminal anywhere, stdout and stderr in one buffer in the order
// written. host is ACME_HOST.
func runInProcess(t *testing.T, host string, r tryit.Run) (string, int) {
	return runWith(t, host, r, &commands.Terminal{})
}

// runOnTerminal is runInProcess on a terminal: stdin unless the command
// redirects it, stdout unless it pipes it, and stderr.
func runOnTerminal(t *testing.T, host string, r tryit.Run) (string, int) {
	return runWith(t, host, r, &commands.Terminal{In: r.Stdin == nil, Out: !r.Pipe, Err: true})
}

// runWith runs one transcript command with acme's own newApp and the
// given terminal.
func runWith(t *testing.T, host string, r tryit.Run, term *commands.Terminal) (string, int) {
	t.Helper()
	if r.Args[0] != appName && r.Args[0] != "./"+appName {
		t.Fatalf("%s: the test cannot run %q", r, r.Args[0])
	}
	env := map[string]string{"ACME_TOKEN": pageToken, "ACME_HOST": host}
	for _, kv := range r.Env {
		name, value, _ := strings.Cut(kv, "=")
		env[name] = value
	}
	stdin := ""
	if r.Stdin != nil {
		stdin = *r.Stdin
	}
	var out bytes.Buffer
	app := newApp(func(k string) string { return env[k] }, commands.Options{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &out,
		Terminal: term,
	})
	code := app.Run(r.Args[1:])
	return out.String(), code
}

// checkPage runs every untagged transcript of page on one fresh mockapi.
func checkPage(t *testing.T, page string, least int) {
	runs := pageRuns(t, page, "")
	if len(runs) < least {
		t.Fatalf("found %d commands in %s; the transcripts were not read", len(runs), page)
	}
	host := mockapi(t)
	for _, r := range runs {
		if got, _ := runInProcess(t, host, r); r.Shown(got) != r.Want {
			t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, got, r.Want)
		}
	}
}

func TestAgentsPageTranscripts(t *testing.T) { checkPage(t, agentsPage, 10) }

// TestInputPageTranscripts runs the input page.
func TestInputPageTranscripts(t *testing.T) { checkPage(t, inputPage, 1) }

// TestReadmeTranscripts runs the root README's command-line transcript on
// a terminal, as a reader types it: the table, then a refused delete's
// human line before its JSON line. Blind test 4, E11: the README showed
// the table (a terminal) beside only the JSON line (a pipe).
func TestReadmeTranscripts(t *testing.T) {
	runs := pageRuns(t, readmePage, "")
	host := mockapi(t)
	for _, r := range runs {
		if got, _ := runOnTerminal(t, host, r); r.Shown(got) != r.Want {
			t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, got, r.Want)
		}
	}
}

func TestWalkthroughTranscripts(t *testing.T) { checkPage(t, walkthroughPage, 30) }

// TestWrongEndpoint runs the walkthrough's HTTP 404 block against a
// gateway that answers 404 on every path (mockapi serves its playground
// on every path, so it never answers 404).
func TestWrongEndpoint(t *testing.T) {
	gw := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gw.Close)
	for _, r := range pageRuns(t, walkthroughPage, tagWrongEndpoint) {
		got, code := runInProcess(t, gw.URL, r)
		if got != r.Want || code != exitWrongEndpoint {
			t.Errorf("%s: exit %d\n got:\n%s\nwant (the page):\n%s", r, code, got, r.Want)
		}
	}
}

// TestInterrupted presses Ctrl-C (SIGINT) while the built binary waits
// for a server that never answers: exit 130 and the page's error line.
func TestInterrupted(t *testing.T) {
	arrived, done := make(chan struct{}, 1), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-done:
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(done) }) // runs first: no handler outlives the test
	for _, r := range pageRuns(t, walkthroughPage, tagInterrupted) {
		s := newShell(t, slow.URL)
		cmd := exec.Command(binary, r.Args[1:]...)
		cmd.Env, cmd.Dir = s.env, s.home
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatal("the request never reached the server")
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		err := cmd.Wait()
		code := 0
		if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
			code = ee.ExitCode()
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				code = 128 + int(ws.Signal()) // as a shell shows it
			}
		}
		if code != commandspec.ExitInterrupted || out.String() != r.Want {
			t.Errorf("%s: exit %d\n got:\n%s\nwant (the page):\n%s", r, code, out.String(), r.Want)
		}
	}
}
