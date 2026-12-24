package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"examples/commands/output/columns"
	"examples/commands/output/fakeapi"
	"examples/commands/output/names"
	"tryit"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The end-to-end test builds the acme-env binary and runs every command
// the output guide shows against the fake API served in-process, with a
// temporary HOME, comparing the page's output with the real one.

// guide is the page whose transcripts this example backs.
const guide = "../../../docs/commands/output.md"

// binary is the built acme-env program, shared by every test.
var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "acme-env-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, names.AppName)
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		_ = os.RemoveAll(dir)
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// run runs the binary against host and returns stdout and stderr as one
// stream, in the order written (as a terminal shows them), and the exit
// code.
func run(t *testing.T, host string, env []string, args ...string) (string, int) {
	t.Helper()
	home := t.TempDir()
	cmd := exec.Command(binary, args...)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), envHost + "=" + host}, env...)
	cmd.Dir = home
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), code
}

// TestGuideTranscripts runs every untagged "Try it" command of the guide.
func TestGuideTranscripts(t *testing.T) {
	page, err := os.ReadFile(guide)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(page), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) < 20 {
		t.Fatalf("found %d commands in %s; the transcripts were not read", len(runs), guide)
	}
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	for _, r := range runs {
		args, err := r.AppArgs(names.AppName)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := run(t, srv.URL, r.Env, args...)
		if got != r.Want {
			t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, got, r.Want)
		}
	}
}

// TestExitCodes checks the exits the guide's error lines name.
func TestExitCodes(t *testing.T) {
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"variable", "export", "--project", fakeapi.Project, "--environment", fakeapi.EnvStaging, "-f", names.FormatShell}, 12},
		{[]string{"variable", "export", "--project", fakeapi.Project, "--environment", fakeapi.EnvStaging, "-o", "table"}, 2},
		{[]string{"variable", "value", "--project", fakeapi.Project}, 2},
		{[]string{"variable", "list", "--project", fakeapi.Project, "-o", names.FormatKeys}, 0},
	} {
		if out, code := run(t, srv.URL, nil, tc.args...); code != tc.code {
			t.Errorf("%v: exit %d, want %d\n%s", tc.args, code, tc.code, out)
		}
	}
}

// TestValueWithAnError: a script that reads an empty value is told that the
// answer was not whole, though the handler looks at the value alone.
func TestValueWithAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"variable":{"key":"LOG_LEVEL","value":null,"secret":false}},"errors":[{"message":"the store is down","extensions":{"code":"STORE_DOWN"}}]}`)
	}))
	t.Cleanup(srv.Close)
	out, code := run(t, srv.URL, nil, "variable", "value", "LOG_LEVEL", "--project", fakeapi.Project)
	if want := "\n" + `{"code":"STORE_DOWN","message":"the store is down","exit":11}` + "\n"; code != commandspec.ExitPartial || out != want {
		t.Errorf("exit %d, %q, want 11, %q", code, out, want)
	}
}

// TestCheck is the start-up check: the custom command and the Go format
// the list declares are registered, every jq path and template parses.
func TestCheck(t *testing.T) {
	app := newApp(func(string) string { return "" }, commands.Options{})
	if err := app.Check(); err != nil {
		t.Fatal(err)
	}
}

// TestMarkdownNeedsVariables: the Go format refuses an answer that is not
// a list of variables instead of printing an empty table.
func TestMarkdownNeedsVariables(t *testing.T) {
	var b strings.Builder
	if err := markdown(&b, map[string]any{"id": "t1"}); err == nil {
		t.Fatalf("no error; printed %q", b.String())
	}
}

// TestMarkdownNeedsItsFields: a field the Go format reads and the answer
// lacks printed as empty, a secret variable as no secret.
func TestMarkdownNeedsItsFields(t *testing.T) {
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	list := []string{"variable", "list", "--project", fakeapi.Project, "-o", "markdown"}
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"--select", "key secret environments { name }"}, 0},
		{[]string{"--select", "key"}, commandspec.ExitUsage},
		{[]string{"--select", "key secret environments { id }"}, commandspec.ExitUsage},
		{[]string{"--jq", "map({key})"}, commandspec.ExitOutputFailed},
	} {
		if out, code := run(t, srv.URL, nil, append(slices.Clone(list), tc.args...)...); code != tc.code {
			t.Errorf("%v: exit %d, want %d: %s", tc.args, code, tc.code, out)
		}
	}
}

func TestEnvironmentsColumn(t *testing.T) {
	row := map[string]any{"environments": []any{map[string]any{"name": "production"}, map[string]any{"name": "staging"}}}
	if got := columns.Environments(row); got != "production,staging" {
		t.Errorf("got %q", got)
	}
	if got := columns.Environments(map[string]any{}); got != "" {
		t.Errorf("no environments: got %q", got)
	}
}
