//go:build !windows

package harness

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// childStep and childURL tell the test binary to run one step as the app and
// nothing else: a step's name and the server's address.
const (
	childStep = "SCENARIO_STEP"
	childURL  = "SCENARIO_URL"
)

// signalBase is what a shell adds to the number of the signal that ended a
// program.
const signalBase = 128

// onTerminal runs step i in a process of its own whose streams are a real
// terminal, and types keys once it asks. Stdout is what the terminal showed.
func (p *player) onTerminal(i int, args []string, keys string) Result {
	p.t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		p.t.Skipf("no pseudo-terminal: %v", err)
	}
	defer func() { _ = ptmx.Close() }()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%s/%d", childStep, p.sc.Name, i), childURL+"="+p.srv.srv.URL, "TERM=dumb")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	_ = tty.Close()
	seen := &screen{}
	read := make(chan struct{})
	go func() { defer close(read); seen.fill(ptmx) }()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if keys != "" {
		seen.untilAsked()
		_, _ = ptmx.Write([]byte(keys))
	}
	select {
	case err = <-done:
	case <-time.After(longest):
		_ = cmd.Process.Kill()
		err = <-done
		p.t.Errorf("%s still waited after %s: %q", strings.Join(args, " "), longest, seen.text())
	}
	// Linux ends the read once the program is gone; macOS may not.
	select {
	case <-read:
	case <-time.After(time.Second):
	}
	return Result{Code: exitCode(p.t, err), Stdout: strings.ReplaceAll(seen.text(), "\r", "")}
}

func exitCode(t *testing.T, err error) int {
	var ee *exec.ExitError
	if err == nil {
		return 0
	}
	if !errors.As(err, &ee) {
		t.Fatal(err)
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return signalBase + int(ws.Signal())
	}
	return ee.ExitCode()
}

// screen is what a terminal showed so far.
type screen struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *screen) fill(f *os.File) {
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		s.mu.Lock()
		s.b.Write(buf[:n])
		s.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// untilAsked waits for a question. The program shows it before it turns the
// terminal's echo off, hence the short wait after.
func (s *screen) untilAsked() {
	for end := time.Now().Add(longest); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.ContainsAny(s.text(), ":]") {
			break
		}
	}
	time.Sleep(200 * time.Millisecond)
}
