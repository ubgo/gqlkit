//go:build !windows

package commands_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
