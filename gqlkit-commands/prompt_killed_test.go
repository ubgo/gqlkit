//go:build !windows

package commands

import (
	"os"
	"os/exec"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"golang.org/x/term"
)

// I71 (class guard): every hidden prompt × every signal that ends a
// program (a timeout's SIGTERM, a closed terminal's SIGHUP, SIGQUIT, and
// SIGINT sent from outside): the terminal is as it was before, echo
// included, and the program ends by that signal. An app that catches the
// signal itself gets the terminal back too, and the prompt ends (exit 130);
// a signal the program was started to ignore ends nothing.
func TestAKilledPromptGivesTheTerminalBack(t *testing.T) {
	t.Parallel()
	list, url, kinds := promptSetup(t)
	type run struct {
		name    string
		sig     syscall.Signal
		env     string
		ignored bool
		exit    int
	}
	runs := []run{{name: "caught by the app", sig: syscall.SIGTERM, env: "TESTAPP_CATCH=1", exit: commandspec.ExitInterrupted}, {name: "ignored", sig: syscall.SIGHUP, ignored: true}}
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGINT} {
		exit := signalExitBase + int(s)
		if s == syscall.SIGQUIT {
			exit = 2 // Go's own, after its trace
		}
		runs = append(runs, run{name: s.String(), sig: s, exit: exit})
	}
	for _, k := range kinds {
		if !k.secret {
			continue
		}
		for _, r := range runs {
			t.Run(k.name+"/"+r.name, func(t *testing.T) {
				t.Parallel()
				ptmx, tty, err := pty.Open()
				if err != nil {
					t.Skipf("no pseudo-terminal: %v", err)
				}
				defer func() { _, _ = ptmx.Close(), tty.Close() }()
				go func() { // what the terminal shows
					buf := make([]byte, 1024)
					for {
						if _, err := ptmx.Read(buf); err != nil {
							return
						}
					}
				}()
				before, err := term.GetState(int(tty.Fd()))
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(testapp(t), k.args...)
				if r.ignored {
					cmd = exec.Command("/bin/sh", append([]string{"-c", `trap "" HUP; exec "$@"`, "sh", testapp(t)}, k.args...)...)
				}
				cmd.Env = []string{"TESTAPP_LIST=" + list, "TESTAPP_URL=" + url, "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "TERM=dumb", r.env}
				cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
				cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() { _ = cmd.Wait(); close(done) }()
				defer func() { _ = cmd.Process.Kill(); <-done }()
				same := func() bool {
					now, err := term.GetState(int(tty.Fd()))
					return err == nil && reflect.DeepEqual(now, before)
				}
				for start := time.Now(); same(); time.Sleep(5 * time.Millisecond) {
					if time.Since(start) > ptyWait {
						t.Fatal("it did not ask")
					}
				}
				if err := cmd.Process.Signal(r.sig); err != nil {
					t.Fatal(err)
				}
				if r.ignored {
					select {
					case <-done:
						t.Error("the ignored signal ended it")
					case <-time.After(200 * time.Millisecond):
					}
					if same() {
						t.Error("the ignored signal ended the hidden prompt")
					}
					return
				}
				select {
				case <-done:
				case <-time.After(ptyWait):
					t.Fatal("it did not end")
				}
				code := cmd.ProcessState.ExitCode()
				if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					code = signalExitBase + int(ws.Signal())
				}
				if code != r.exit || !same() {
					t.Errorf("exit %d, want %d; the terminal is as before: %v", code, r.exit, same())
				}
			})
		}
	}
}
