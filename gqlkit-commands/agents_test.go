package commands

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Agent promises A1–A9 (spec section 7), one named test each.

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

// golden compares got with testdata/name, or rewrites it with -update.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the golden file (run with -update to accept)\n got: %s", name, got)
	}
}

// blockingReader is a stdin that never answers: reading it hangs the run,
// which the harness reports as a failure after its guard time.
type blockingReader struct{}

func (blockingReader) Read([]byte) (int, error) { select {} }

func TestA1NonInteractive(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[]`)
	e.fake.on("deleteVariable", `true`)
	e.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	// Commands that need no input never read stdin, even one that never
	// closes (an agent's open pipe).
	e.setup = func(a *App) { a.in = blockingReader{} }
	for _, args := range [][]string{{"var", "list"}, {"whoami"}, {"describe", "--json"}, {"var", "delete", "K", "--yes"}} {
		if r := e.run("", args...); r.code != 0 {
			t.Fatalf("%v: exit %d %s", args, r.code, r.stderr)
		}
	}
	e.setup = nil
	// A needed prompt with no terminal fails with exit 2 naming the flag.
	r := e.run("", "login")
	if r.code != commandspec.ExitUsage || !strings.Contains(r.errLine(t).Message, "--token-stdin") {
		t.Fatalf("login: exit %d %s", r.code, r.stderr)
	}
	// A confirmation needs --yes (exit 10), also on a terminal with --no-input.
	if r = e.run("", "var", "delete", "K"); r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("confirm: exit %d %s", r.code, r.stderr)
	}
	e.tty = [3]bool{true, true, true}
	if r = e.run("y\n", "var", "delete", "K", "--no-input"); r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("--no-input: exit %d %s", r.code, r.stderr)
	}
	if r = e.run("", "login", "--no-input"); r.code != commandspec.ExitUsage {
		t.Fatalf("login --no-input: exit %d %s", r.code, r.stderr)
	}
}

func TestA2StableJSON(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("order", `{"id":"o_1","number":"#1","status":"PAID","total":12.5,"customer":{"id":"c_1","email":"alice@example.com","name":"Alice"},"createdAt":"2026-12-19T09:00:00Z"}`)
	// In a pipe: compact JSON of the unwrapped answer, schema field names,
	// one line.
	r := e.run("", "order", "get", "o_1")
	want := `{"id":"o_1","number":"#1","status":"PAID","total":12.5,"customer":{"id":"c_1","email":"alice@example.com","name":"Alice"},"createdAt":"2026-12-19T09:00:00Z"}` + "\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("pipe: exit %d\n got %q\nwant %q", r.code, r.stdout, want)
	}
	// --json on a terminal gives the same bytes.
	e.tty = [3]bool{false, true, false}
	if r = e.run("", "order", "get", "o_1", "--json"); r.stdout != want {
		t.Fatalf("--json on a terminal: %q", r.stdout)
	}
	// --select changes the shape, and only it.
	e.tty = [3]bool{}
	e.fake.on("order", `{"id":"o_1","status":"PAID"}`)
	r = e.run("", "order", "get", "o_1", "--select", "id status")
	if r.stdout != `{"id":"o_1","status":"PAID"}`+"\n" || !strings.Contains(e.fake.requests()[len(e.fake.requests())-1].Query, "{ id status }") {
		t.Fatalf("--select: %q", r.stdout)
	}
}

func TestA3OneJSONErrorLine(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"errors":[{"message":"Order not found","path":["order"],"extensions":{"code":"record.not_found"}}]}`, map[string]string{"X-Request-Id": "req_42"}
	}
	r := e.run("", "order", "get", "o_404", "--verbose")
	if r.code != commandspec.ExitNotFound {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimRight(r.stderr, "\n"), "\n")
	last := lines[len(lines)-1]
	var m map[string]any
	if err := json.Unmarshal([]byte(last), &m); err != nil {
		t.Fatalf("last stderr line is not JSON: %q", r.stderr)
	}
	if m["code"] != "record.not_found" || m["message"] != "Order not found" || m["exit"] != float64(commandspec.ExitNotFound) || m["requestId"] != "req_42" {
		t.Fatalf("error %v", m)
	}
	if p, _ := m["path"].([]any); len(p) != 1 || p[0] != "order" {
		t.Fatalf("path %v", m["path"])
	}
	for _, l := range lines[:len(lines)-1] {
		if strings.HasPrefix(l, "{") {
			t.Fatalf("more than one JSON line on stderr: %q", r.stderr)
		}
	}
	if r.stdout != "" {
		t.Fatalf("stdout on error: %q", r.stdout)
	}
	// Usage errors use the same line.
	r = e.run("", "order", "get")
	if r.code != commandspec.ExitUsage || r.errLine(t).Code != CodeUsage || strings.Count(r.stderr, "\n") != 1 {
		t.Fatalf("usage: exit %d %q", r.code, r.stderr)
	}
}

func TestA4ExitCodesDocumented(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	r := e.run("", "describe", "--json")
	var d struct {
		ExitCodes map[string]string `json:"exitCodes"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
		t.Fatal(err)
	}
	llms := e.run("", "describe", "--llms").stdout
	for code, name := range commandspec.ExitNames {
		if d.ExitCodes[strconv.Itoa(code)] != name {
			t.Fatalf("describe exitCodes[%d] = %q, want %q", code, d.ExitCodes[strconv.Itoa(code)], name)
		}
		if !strings.Contains(llms, name) {
			t.Fatalf("llms.txt does not document exit %d (%s)", code, name)
		}
	}
}

func TestA5DescribeGolden(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	r := e.run("", "describe", "--json")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, []byte(r.stdout), "", "  "); err != nil {
		t.Fatal(err)
	}
	golden(t, "describe.golden.json", pretty.Bytes())
	// commands --json is the same.
	if r2 := e.run("", "commands", "--json"); r2.stdout != r.stdout {
		t.Fatal("commands --json differs from describe --json")
	}
	// One command; hidden commands are described when named.
	for _, args := range [][]string{{"describe", "--json", "order", "cancel"}, {"describe", "--json", "key", "current"}} {
		if r := e.run("", args...); r.code != 0 || !strings.Contains(r.stdout, `"command":{`) {
			t.Fatalf("%v: exit %d %s", args, r.code, r.stderr)
		}
	}
	if r := e.run("", "describe", "--json", "no", "such"); r.code != commandspec.ExitUsage {
		t.Fatalf("unknown command: exit %d", r.code)
	}
}

func TestA6DryRunGolden(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	r := e.run("postgres://secret", "var", "set", "DB", "--value-stdin", "--secret", "-e", "prod", "--dry-run")
	if r.code != 0 || len(e.fake.requests()) != 0 {
		t.Fatalf("exit %d, %d requests, %s", r.code, len(e.fake.requests()), r.stderr)
	}
	out := strings.ReplaceAll(r.stdout, e.fake.srv.URL, "http://127.0.0.1:PORT")
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, []byte(out), "", "  "); err != nil {
		t.Fatal(err)
	}
	golden(t, "dryrun.golden.json", pretty.Bytes())
	if strings.Contains(out, "postgres://secret") || strings.Contains(out, "tok_123") {
		t.Fatal("dry run shows a secret")
	}
}

func TestA7SecretsMaskedForAgents(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[{"id":"v_1","key":"DB","secret":true,"value":"postgres://secret","note":null,"updatedAt":null}]`)
	if r := e.run("", "var", "list", "--json"); strings.Contains(r.stdout, "postgres://secret") {
		t.Fatalf("--json shows a secret: %q", r.stdout)
	}
	if r := e.run("", "var", "list", "--json", "--show-secrets"); !strings.Contains(r.stdout, "postgres://secret") {
		t.Fatalf("--show-secrets: %q", r.stdout)
	}
}

func TestA8LlmsTxt(t *testing.T) {
	t.Parallel()
	files := genFiles(t, shopSDL, shopConfig)
	e := newEnv(t, files[commandspec.ListFile])
	r := e.run("", "describe", "--llms")
	if r.code != 0 || r.stdout != string(files[commandspec.LlmsFile]) {
		t.Fatalf("describe --llms differs from the generated llms.txt (exit %d)", r.code)
	}
	for _, want := range []string{"--token-stdin", "ACME_TOKEN", "var set", "--dry-run"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("llms.txt lacks %q", want)
		}
	}
}

func TestA9NoColourInPipes(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[{"id":"v_1","key":"A","secret":false,"value":"x","note":null,"updatedAt":null}]`)
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"errors":[{"message":"nope"}]}`, nil
	}
	for _, args := range [][]string{{"var", "list"}, {"var", "list", "-o", "table"}, {"order", "get", "o_1", "--verbose"}, {"--help"}, {"describe"}} {
		r := e.run("", args...)
		if strings.Contains(r.stdout+r.stderr, "\x1b[") {
			t.Fatalf("%v: escape codes in a pipe", args)
		}
		if strings.ContainsAny(r.stderr, "⠋⠙⠹⠸|") {
			t.Fatalf("%v: progress on a piped stderr: %q", args, r.stderr)
		}
	}
}
