//go:build !windows

package commands_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"golang.org/x/term"
)

// childURL makes the test binary the sample program itself, for what a run does
// to its own process.
const childURL = "ACME_TEST_URL"

func TestMain(m *testing.M) {
	url := os.Getenv(childURL)
	if url == "" {
		os.Exit(m.Run())
	}
	s := &session{t: &testing.T{}, stdin: os.Stdin, stdoutTo: os.Stdout, in: term.IsTerminal(0), out: term.IsTerminal(1), err: term.IsTerminal(2), direct: true, code: runsPrograms}
	commands.End(s.app(url).Execute(os.Args[1:]))
}

func child(url string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), childURL+"="+url)
	return cmd
}

// ended waits for a program, and gives the signal it ended by, if any.
func ended(t *testing.T, cmd *exec.Cmd) (by syscall.Signal) {
	t.Helper()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the program does not end")
	}
	ws, _ := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if ws.Signaled() {
		by = ws.Signal()
	}
	return by
}

// Ctrl-C ends a request, an endless --jq and an output nobody reads, by the
// signal itself, and says what became of a change.
func TestCtrlC(t *testing.T) {
	t.Parallel()
	asking := make(chan struct{}, 10)
	hold := make(chan struct{})
	defer close(hold)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		asking <- struct{}{}
		switch r.Header.Get("X-Case") {
		case "hold":
			select {
			case <-hold:
			case <-r.Context().Done():
			}
		case "big":
			_, _ = io.WriteString(w, data("renderReport", quoted(strings.Repeat("x", 1<<20))))
		default:
			_, _ = io.WriteString(w, data("renderReport", `"x"`))
		}
	}))
	defer server.Close()
	for name, c := range map[string]struct {
		args  []string
		serve string
		says  string
	}{
		"a change":       {[]string{"widget", "delete", "draft-1", "--workspace", "w"}, "hold", "may have run"},
		"an endless jq":  {[]string{"report", "render", "1", "--output", "x", "--jq", "def f: f; f"}, "", "interrupted"},
		"nobody reading": {[]string{"report", "render", "1", "--output", "x"}, "big", "interrupted"},
	} {
		cmd := child(server.URL, c.args...)
		cmd.Env = append(cmd.Env, "ACME_TEST_CASE="+c.serve)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stdout = w
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
		<-asking
		time.Sleep(300 * time.Millisecond) // it now prints, or waits
		_ = cmd.Process.Signal(os.Interrupt)
		by := ended(t, cmd)
		_ = r.Close()
		if by != syscall.SIGINT || !strings.Contains(stderr.String(), `"code":"interrupted"`) || !strings.Contains(stderr.String(), c.says) {
			t.Errorf("%s: ended by %v: %s", name, by, stderr.String())
		}
	}
}

// screen collects what a terminal shows.
type screen struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *screen) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.text.String() }

// waitFor waits until the terminal shows a text.
func (s *screen) waitFor(t *testing.T, text string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if strings.Contains(s.String(), text) {
			return
		}
	}
	t.Fatalf("the terminal never shows %q: %q", text, s.String())
}

// A secret typed at a real terminal is not shown, its keys are edits, and the
// terminal shows what is typed again whichever way the prompt ends.
func TestHiddenPrompt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		keys string
		kill syscall.Signal
		sent string
		by   syscall.Signal
		exit int
	}{
		"typed":            {keys: "wrong\x15hush-é\x7f\x7fhush\r", sent: "hushhush"},
		"Ctrl-C":           {keys: "hush\x03", by: syscall.SIGINT},
		"Ctrl-D at once":   {keys: "\x04"},
		"killed meanwhile": {kill: syscall.SIGTERM, exit: 143},
	} {
		s := &session{t: t}
		server := httptest.NewServer(http.HandlerFunc(s.serve))
		cmd := child(server.URL, "variable", "set", "DB")
		tty, err := pty.Start(cmd)
		if err != nil {
			t.Skip("no pseudo-terminal:", err)
		}
		var shown screen
		copied := make(chan struct{})
		go func() { _, _ = io.Copy(&shown, tty); close(copied) }()
		shown.waitFor(t, "value: ")
		time.Sleep(100 * time.Millisecond) // the prompt comes before the raw mode
		if c.kill != 0 {
			_ = cmd.Process.Signal(c.kill)
		} else {
			_, _ = io.WriteString(tty, c.keys)
		}
		by := ended(t, cmd)
		echo := echoes(tty)
		_ = tty.Close()
		<-copied
		server.Close()
		if by != c.by || c.exit != 0 && cmd.ProcessState.ExitCode() != c.exit || strings.Contains(shown.String(), "hush") {
			t.Errorf("%s: ended by %v, shows %q", name, by, shown.String())
		}
		if echo != nil && !*echo {
			t.Errorf("%s: the terminal is left without echo", name)
		}
		sent := s.sent()
		if c.sent == "" && len(sent) > 0 || c.sent != "" && (len(sent) != 1 || sent[0].Variables["value"] != c.sent) {
			t.Errorf("%s: sent %v", name, sent)
		}
	}
}

// echoes is whether a terminal shows what is typed; nil where nobody can say.
func echoes(tty *os.File) *bool {
	stty := exec.Command("stty", "-a")
	stty.Stdin = tty
	out, err := stty.Output()
	if err != nil {
		return nil
	}
	on := strings.Contains(string(out), " echo ") || strings.Contains(string(out), "\necho ")
	return &on
}
