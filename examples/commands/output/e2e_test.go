package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"examples/commands/output/cmdlist"
	"examples/commands/output/fakeapi"
	"tryit"
)

// The end-to-end test builds the acme-env binary and runs every command
// the output guide shows against the fake API served in-process, with a
// temporary HOME, comparing the page's output with the real one.

// binary is the built acme-env program, shared by every test.
var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "acme-env-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "acme-env")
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

// TestGuideTranscripts runs every "Try it" command of the guide.
func TestGuideTranscripts(t *testing.T) {
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	tryit.Page{Path: "../../../docs/commands/output.md", Run: func(t *testing.T, r tryit.Run) (string, int, bool) {
		if r.Args[0] != "acme-env" || r.Stdin != nil {
			t.Fatalf("%s: the test cannot run it", r)
		}
		out, code := run(t, srv.URL, r.Env, r.Args[1:]...)
		return out, code, false
	}}.Check(t, 15)
}

// TestExitCodes checks the exits the guide's error lines name.
func TestExitCodes(t *testing.T) {
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"variable", "export", "--project", fakeapi.Project, "--environment", fakeapi.EnvStaging, "-f", "shell"}, 12},
		{[]string{"variable", "export", "--project", fakeapi.Project, "--environment", fakeapi.EnvStaging, "-o", "table"}, 2},
		{[]string{"variable", "list", "--project", fakeapi.Project, "-o", "markdown", "--select", "key"}, 2},
		{[]string{"variable", "list", "--project", fakeapi.Project, "-o", "keys"}, 0},
	} {
		if out, code := run(t, srv.URL, nil, tc.args...); code != tc.code {
			t.Errorf("%v: exit %d, want %d\n%s", tc.args, code, tc.code, out)
		}
	}
}

// TestMarkdownPrintsNoSecret: a Go format that prints a secret by mistake
// prints [redacted].
func TestMarkdownPrintsNoSecret(t *testing.T) {
	row := cmdlist.VariableListRow{Key: "DB", Secret: true, Environments: []cmdlist.VariableListRowEnvironments{{Name: "production"}, {Name: "staging"}}}
	if err := json.Unmarshal([]byte(`"pg-2f9c1e"`), &row.Value); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := markdown(&b, []cmdlist.VariableListRow{row}); err != nil || !strings.HasSuffix(b.String(), "| `DB` | true | production,staging |\n") {
		t.Errorf("%v %q", err, b.String())
	}
	if got := fmt.Sprintf("%v", row); strings.Contains(got, "pg-") || !strings.Contains(got, "[redacted]") {
		t.Errorf("the row prints as %s", got)
	}
}

// TestMaskMode: with ACME_ENV_AGENT=1 no command and no flag prints a secret,
// and the log never has the answer of a sensitive command.
func TestMaskMode(t *testing.T) {
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	for _, line := range []string{
		"variable list --project widgets --show-secrets",
		"variable export --project widgets --environment production",
		"token create --name x -o yaml",
		"api graphql --show-secrets --query {tokens{token}}",
	} {
		plain, _ := run(t, srv.URL, []string{envLog + "=1"}, strings.Fields(line)...)
		masked, code := run(t, srv.URL, []string{envAgent + "=1"}, strings.Fields(line)...)
		shows := func(s string) bool { return strings.Contains(s, "pg-2f9c1e") || strings.Contains(s, "tok_demo") }
		if code != 0 || !shows(plain) || shows(masked) {
			t.Errorf("%s: exit %d\n%s%s", line, code, plain, masked)
		}
		if strings.HasPrefix(line, "variable export") && !strings.Contains(plain, "answer not logged (sensitive)") {
			t.Errorf("%s: the answer was logged: %s", line, plain)
		}
	}
}
