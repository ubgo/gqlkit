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
	"syscall"
	"testing"
	"time"
)

// H62: a shell starts a script's background job with the interrupt ignored, and
// the Ctrl-C meant for the foreground does not end it.
func TestRegressionBackgroundJobGoesOn(t *testing.T) {
	t.Parallel()
	asking, goOn := make(chan struct{}, 1), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		asking <- struct{}{}
		<-goOn
		_, _ = io.WriteString(w, data("widget", widgetJSON))
	}))
	defer server.Close()
	cmd := child(server.URL, "widget", "get", "w1", "--workspace", "w")
	args := append([]string{"-c", `trap "" INT; exec "$0" "$@"`}, cmd.Args...)
	job := exec.Command("sh", args...)
	job.Env = cmd.Env
	var out, errs bytes.Buffer
	job.Stdout, job.Stderr = &out, &errs
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	<-asking
	_ = job.Process.Signal(os.Interrupt)
	time.Sleep(100 * time.Millisecond)
	close(goOn)
	if by := ended(t, job); by != 0 || job.ProcessState.ExitCode() != 0 || out.String() != widgetJSON+"\n" {
		t.Errorf("ended by %v, exit %d: %s%s", by, job.ProcessState.ExitCode(), out.String(), errs.String())
	}
}

// I56: Ctrl-C does not wait until the secrets of a large answer are known.
func TestRegressionCtrlCWhileSecretsAreRead(t *testing.T) {
	t.Parallel()
	asking := make(chan struct{}, 1)
	answer := data("variables", secretRows(100000))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, answer)
		asking <- struct{}{}
	}))
	defer server.Close()
	cmd := child(server.URL, "variable", "list")
	unread, out, err := os.Pipe() // so it cannot end by itself
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = unread.Close(), out.Close() }()
	cmd.Stdout = out
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	<-asking
	time.Sleep(100 * time.Millisecond)
	_ = cmd.Process.Signal(os.Interrupt)
	if by := ended(t, cmd); by != syscall.SIGINT || !strings.Contains(errs.String(), `"code":"interrupted"`) {
		t.Errorf("ended by %v: %.300s", by, errs.String())
	}
}
