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

// pageToken is the token the pages say is set.
const pageToken = "tok_demo"

// appName is the program a transcript runs; "./acme" is the same.
const appName = "acme"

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
	code := app.Execute(r.Args[1:])
	return out.String(), code
}

// checkPage runs the transcripts of a page tagged tag against host, in page
// order.
func checkPage(t *testing.T, page, tag string, least int, run func(*testing.T, tryit.Run) (string, int)) {
	t.Helper()
	tryit.Page{Path: page, Tag: tag, Run: func(t *testing.T, r tryit.Run) (string, int, bool) {
		out, code := run(t, r)
		return out, code, false
	}}.Check(t, least)
}

// piped runs a command as an agent does, against host.
func piped(host string) func(*testing.T, tryit.Run) (string, int) {
	return func(t *testing.T, r tryit.Run) (string, int) { return runInProcess(t, host, r) }
}

func TestAgentsPageTranscripts(t *testing.T) { checkPage(t, agentsPage, "", 10, piped(mockapi(t))) }

func TestInputPageTranscripts(t *testing.T) { checkPage(t, inputPage, "", 3, piped(mockapi(t))) }

func TestWalkthroughTranscripts(t *testing.T) {
	checkPage(t, walkthroughPage, "", 14, piped(mockapi(t)))
}

// TestReadmeTranscripts runs the root README's command-line transcript on
// a terminal, as a reader types it: the table, then a refused delete's
// human line before its JSON line.
func TestReadmeTranscripts(t *testing.T) {
	host := mockapi(t)
	checkPage(t, readmePage, "", 2, func(t *testing.T, r tryit.Run) (string, int) { return runOnTerminal(t, host, r) })
}

// TestWrongEndpoint runs the walkthrough's HTTP 404 block against a
// gateway that answers 404 on every path (mockapi serves its playground
// on every path, so it never answers 404).
func TestWrongEndpoint(t *testing.T) {
	gw := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gw.Close)
	checkPage(t, walkthroughPage, tagWrongEndpoint, 1, piped(gw.URL))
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
	checkPage(t, walkthroughPage, tagInterrupted, 1, func(t *testing.T, r tryit.Run) (string, int) {
		return interrupted(t, slow.URL, r.Args[1:], arrived)
	})
}

// interrupted runs the binary, interrupts it once its request arrived, and
// gives what it printed and its exit code as a shell shows it.
func interrupted(t *testing.T, host string, args []string, arrived <-chan struct{}) (string, int) {
	t.Helper()
	s := newShell(t, host)
	cmd := exec.Command(binary, args...)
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
	var ended *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &ended) {
		t.Fatalf("the program ended well: %v", err)
	}
	if ws, ok := ended.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return out.String(), 128 + int(ws.Signal())
	}
	return out.String(), ended.ExitCode()
}
