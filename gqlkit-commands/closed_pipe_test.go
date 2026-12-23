//go:build !windows

package commands

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 4, E13: a reader that stops early (`catalog product list
// --all | head -1`) ended a streamed run with SIGPIPE (exit 141, which
// the fixed exit table does not list) and a collected one with exit 0 or
// 141 depending on whether the answer fit the pipe's buffer. Every
// format (NDJSON, json, --json, yaml, table), streamed (--all in a pipe)
// and collected (one page, --all with a format named), with the reader
// closing after its first line, ends the same way: exit 0, nothing on
// stderr, and a streamed run asks for no page after the reader left.
func TestClosedOutputPipeExitsQuietly(t *testing.T) {
	t.Parallel()
	const total, pageMax = 3000, 250
	srv := newGQLServer(t, func(field string, vars map[string]any, _ int) (any, []map[string]any) {
		if field != "products" {
			return nil, []map[string]any{{"message": "no such field"}}
		}
		page, errs := relayPage(vars, total, pageMax)
		if m, ok := page.(map[string]any); ok {
			// Long titles: one page is far more than a pipe's buffer.
			for _, n := range m["nodes"].([]any) {
				p := n.(map[string]any)
				p["title"] = p["title"].(string) + " " + strings.Repeat("x", 400)
			}
		}
		return page, errs
	})
	list := listFrom(t, catalogSettings, func(m *commandgen.Model) error {
		m.Paging.MaxItems = 10 * total
		return nil
	})
	for _, tc := range []struct {
		name     string
		args     []string
		streamed bool
	}{
		{"ndjson --all", []string{"--all"}, true},
		{"ndjson --all --limit", []string{"--all", "--limit", "2000"}, true},
		{"json --all", []string{"--all", "-o", "json"}, false},
		{"--json --all", []string{"--all", "--json"}, false},
		{"yaml --all", []string{"--all", "-o", "yaml"}, false},
		{"table --all", []string{"--all", "-o", "table"}, false},
		{"json page", []string{"--first", "250", "-o", "json"}, false},
		{"yaml page", []string{"--first", "250", "-o", "yaml"}, false},
		{"table page", []string{"--first", "250", "-o", "table"}, false},
		{"pipe default page", []string{"--first", "250"}, false},
	} {
		before := len(srv.requests())
		code, stderr := runClosingReader(t, list, srv.url, append([]string{"product", "list"}, tc.args...))
		if code != commandspec.ExitOK || stderr != "" {
			t.Errorf("%s: a reader that stopped early gave exit %d, stderr %q; want 0 and nothing", tc.name, code, stderr)
		}
		if asked := len(srv.requests()) - before; tc.streamed && asked >= total/pageMax {
			t.Errorf("%s: asked for %d pages after the reader left", tc.name, asked)
		}
	}
}

// runClosingReader runs the testapp binary with stdout a pipe whose
// reader takes one line and closes it, as `| head -1` does. The exit
// code of a program a signal ended is 128 + the signal, as a shell
// reports it.
func runClosingReader(t *testing.T, list, url string, args []string) (int, string) {
	t.Helper()
	cmd := exec.Command(testapp(t), args...)
	cmd.Env = []string{"TESTAPP_LIST=" + list, "TESTAPP_URL=" + url, "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	_ = out.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("%v did not end after its reader left", args)
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0, errOut.String()
	case errors.As(err, &ee):
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return signalExitBase + int(ws.Signal()), errOut.String()
		}
		return ee.ExitCode(), errOut.String()
	}
	t.Fatal(err)
	return 0, ""
}
