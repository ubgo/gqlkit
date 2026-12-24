//go:build !windows

package commands_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// runsPrograms gives the sample program the handler the guide shows under "Run
// another program". --keep-env has it ask the API first.
func runsPrograms(code *cmdlist.Code) {
	code.RunCommand = func(c *commands.Ctx, in cmdlist.RunInput) error {
		if in.KeepEnv {
			if _, err := commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{}); err != nil {
				return err
			}
		}
		cmd := exec.CommandContext(c.Context, in.Passthrough[0], in.Passthrough[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
		err := cmd.Run()
		if os.Getenv("ACME_TEST_CASE") == "late" { // the app hears of Ctrl-C once its program has ended
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
			<-c.Context.Done()
		}
		return commands.PassExit(err)
	}
}

// The program ends when the one it runs ends, whoever still holds its streams.
func TestRegressionRunEndsWithItsProgram(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"an open stdin":            "echo done; exit 7",
		"a job left in background": "sleep 30 & echo done; exit 7",
		"a reader of stdin":        "read line; echo $line; exit 7",
	} {
		cmd := child("http://127.0.0.1:1", "run", "--", "sh", "-c", script)
		in, err := cmd.StdinPipe() // nobody closes it
		if err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "out")
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stdout = f
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		start := time.Now()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(in, "done\n")
		ended(t, cmd)
		took := time.Since(start)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // the job left
		_, _ = in.Close(), f.Close()
		text, _ := os.ReadFile(out)
		if code := cmd.ProcessState.ExitCode(); code != 7 || string(text) != "done\n" || took > 15*time.Second {
			t.Errorf("%s: exit %d after %v, %q", name, code, took, text)
		}
	}
}

// The program gets the terminal itself, and Ctrl-C is its own: the app waits
// for it and ends as it ended.
func TestRegressionRunOnATerminal(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Ctrl-C ends the app at once here")
	}
	for name, c := range map[string]struct {
		script, keys, shows string
		code                int
		by                  syscall.Signal
	}{
		"a terminal":        {script: "test -t 0 && test -t 1 && test -t 2 && echo ready; read x; echo got-$x; exit 4", keys: "word\r", shows: "got-word", code: 4},
		"cleans up":         {script: "trap 'sleep 0.3; echo cleaned; exit 9' INT; echo ready; while :; do sleep 0.05; done", keys: "\x03", shows: "cleaned", code: 9},
		"takes many Ctrl-C": {script: "n=0; trap 'n=$((n+1)); echo int-$n; test $n = 2 && exit 6' INT; echo ready; while :; do sleep 0.05; done", keys: "\x03\x03", shows: "int-2", code: 6},
		"ends by Ctrl-C":    {script: "echo ready; exec sleep 30", keys: "\x03", code: 130},
	} {
		cmd := child("http://127.0.0.1:1", "run", "--", "sh", "-c", c.script)
		tty, err := pty.Start(cmd)
		if err != nil {
			t.Skip("no pseudo-terminal:", err)
		}
		var shown screen
		copied := make(chan struct{})
		go func() { _, _ = io.Copy(&shown, tty); close(copied) }()
		shown.waitFor(t, "ready")
		time.Sleep(100 * time.Millisecond)
		for _, key := range strings.SplitAfter(c.keys, "\x03") {
			_, _ = io.WriteString(tty, key)
			time.Sleep(300 * time.Millisecond)
		}
		by := ended(t, cmd)
		_ = tty.Close()
		<-copied
		if code := cmd.ProcessState.ExitCode(); code != c.code && by != syscall.SIGINT || by == syscall.SIGINT && c.code != 130 || !strings.Contains(shown.String(), c.shows) || strings.Contains(shown.String(), `"code"`) {
			t.Errorf("%s: exit %d, ended by %v, shows %q", name, code, by, shown.String())
		}
	}
}

// Ctrl-C before the program runs, and a SIGTERM while it does, are the app's.
func TestRegressionRunIsEnded(t *testing.T) {
	t.Parallel()
	asked := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()
	var stderr bytes.Buffer
	cmd := child(server.URL, "run", "--keep-env", "--", "echo", "never")
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	<-asked
	_ = cmd.Process.Signal(os.Interrupt)
	if by := ended(t, cmd); by != syscall.SIGINT || !strings.Contains(stderr.String(), `"code":"interrupted"`) {
		t.Errorf("Ctrl-C during a lookup: ended by %v: %s", by, stderr.String())
	}
	stderr.Reset()
	cmd = child(server.URL, "run", "--", "sh", "-c", "exit 9")
	cmd.Env = append(cmd.Env, "ACME_TEST_CASE=late")
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if by := ended(t, cmd); by != 0 || cmd.ProcessState.ExitCode() != 9 || stderr.Len() > 0 {
		t.Errorf("a late Ctrl-C: ended by %v, exit %d: %s", by, cmd.ProcessState.ExitCode(), stderr.String())
	}
	cmd = child(server.URL, "run", "--", "sh", "-c", "echo ready; exec sleep 30")
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadFull(out, make([]byte, len("ready")))
	_ = cmd.Process.Signal(syscall.SIGTERM)
	ended(t, cmd)
	if code := cmd.ProcessState.ExitCode(); code != 143 {
		t.Errorf("SIGTERM: exit %d: %s", code, stderr.String())
	}
}
