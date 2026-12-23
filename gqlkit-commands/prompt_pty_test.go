//go:build !windows

package commands

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The prompt suites run the testapp binary on a pseudo-terminal, as a
// person's terminal and many agent harnesses give one: stdin, stdout and
// stderr on a pty unless a case puts one of them on a pipe.

// ptySDL has every kind of prompt: a [y/N] confirmation (removeItem),
// a typed-back one (dropItem, Confirm.Match), a generated secret prompt
// (echo's message), and the added commands probe secret (Ctx.ReadSecret)
// and probe confirm (Ctx.Confirm).
const ptySDL = `
type Item { id: ID! name: String }
type Query { item(id: ID!): Item echo(message: String!): String }
type Mutation { removeItem(id: ID!): Boolean! dropItem(id: ID!): Boolean! }
`

// promptKind is one kind of prompt: the command line that asks it, the
// text it asks with, the exit and message words when it may not ask, and
// a person's answer with the exit it gives.
type promptKind struct {
	name   string
	args   []string
	asks   string
	exit   int
	says   string
	answer string
	secret bool
}

// promptSetup writes the prompt list and starts its server; kinds are
// the prompt kinds with their command lines as the list names them.
func promptSetup(t *testing.T) (list, url string, kinds []promptKind) {
	t.Helper()
	b := genList(t, ptySDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("echo").Arg("message").Secret = true
		m.Field("dropItem").Confirm = &commandspec.Confirm{Match: "id"}
		m.Add(&commandspec.Command{Name: "probe secret", Kind: commandspec.KindCustom, Summary: "Read a secret", Custom: &commandspec.CustomSpec{
			Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"token-stdin": {Type: commandspec.CustomFlagBool}},
		}})
		m.Add(&commandspec.Command{Name: "probe confirm", Kind: commandspec.KindCustom, Summary: "Ask first", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return do(pos(m, "removeItem", "id"), pos(m, "dropItem", "id"), confirm(m, "removeItem", "Remove {id}?", ""))
	}))
	list = filepath.Join(t.TempDir(), "list.json")
	if err := os.WriteFile(list, b, 0o600); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, c := range decodeList(t, b).Commands {
		names[fieldOrName(c.Field, c.Name)] = c.Name
	}
	words := func(field string, more ...string) []string { return append(strings.Fields(names[field]), more...) }
	srv := newGQLServer(t, func(field string, vars map[string]any, _ int) (any, []map[string]any) {
		if field == "echo" {
			return vars["message"], nil
		}
		return true, nil
	})
	return list, srv.url, []promptKind{
		{"confirm y/N", words("removeItem", "1"), "[y/N]", commandspec.ExitConfirmationRequired, "--yes", "y", false},
		{"typed back", words("dropItem", "1"), "to confirm:", commandspec.ExitConfirmationRequired, "--confirm", "1", false},
		{"generated secret", words("echo"), "message:", commandspec.ExitUsage, "--message-stdin", "hunter2", true},
		{"Ctx.ReadSecret", words("probe secret"), "Token:", commandspec.ExitUsage, "--token-stdin", "abc", true},
		{"Ctx.Confirm", words("probe confirm"), "Go ahead? [y/N]", commandspec.ExitConfirmationRequired, "--yes", "y", false},
	}
}

func fieldOrName(field, name string) string {
	if field != "" {
		return field
	}
	return name
}

// ptySetting is how a run is not meant for a person: a flag, the mask
// mode, or a stream that is no terminal.
type ptySetting struct {
	name           string
	flags          []string
	env            []string
	pipeIn, pipeTo bool
}

var agentSettings = []ptySetting{
	{name: "--json", flags: []string{"--json"}},
	{name: "-o json", flags: []string{"-o", "json"}},
	{name: "mask mode", env: []string{"TESTAPP_MASK=1"}},
	{name: "stdin not a terminal", pipeIn: true},
}

// Blind test 4, E3: on a pseudo-terminal `acme todo delete 2 --json` and
// `acme echo --json` asked and waited, and the agents guide's advice for
// a pty (pass --json) did not prevent it. Every kind of prompt, under
// every setting that says the run is for a program (--json, -o json, the
// mask mode) or with stdin no terminal, never waits: a confirmation is
// exit 10, a secret exit 2 naming its --<flag>-stdin, and the question is
// never asked. A person on a terminal is still asked (and answered), with
// stdout on the terminal or piped (`acme todo delete 1 | jq`).
func TestPromptsNeverWaitForAnAgent(t *testing.T) {
	t.Parallel()
	list, url, kinds := promptSetup(t)
	for _, k := range kinds {
		for _, s := range agentSettings {
			t.Run(k.name+"/"+s.name, func(t *testing.T) {
				t.Parallel()
				r := runOnPty(t, list, url, s, append(append([]string{}, k.args...), s.flags...), "")
				if r.waited {
					t.Fatalf("it waited at the prompt; transcript %q", r.transcript)
				}
				if r.code != k.exit || !strings.Contains(r.message, k.says) {
					t.Fatalf("exit %d message %q, want exit %d naming %s; transcript %q", r.code, r.message, k.exit, k.says, r.transcript)
				}
				if strings.Contains(r.transcript, k.asks) {
					t.Fatalf("the question was asked: %q", r.transcript)
				}
			})
		}
		for _, s := range []ptySetting{{name: "a person"}, {name: "a person, stdout piped", pipeTo: true}} {
			t.Run(k.name+"/"+s.name, func(t *testing.T) {
				t.Parallel()
				r := runOnPty(t, list, url, s, k.args, k.answer+"\r")
				if r.waited || r.code != 0 || !strings.Contains(r.transcript, k.asks) {
					t.Fatalf("a person was not asked and answered: exit %d waited %v; transcript %q", r.code, r.waited, r.transcript)
				}
			})
		}
	}
}

// Blind test 4, E12: Ctrl-D at the hidden secret prompt was ignored (the
// terminal stays in line mode and the read saw no end); only Ctrl-D then
// Enter ended it. At every hidden prompt (the generated one, Ctx.ReadSecret)
// Ctrl-D ends the run at once as an empty answer does: exit 2, "nothing
// typed for the ...". Ctrl-C there is exit 130, and Backspace edits.
func TestCtrlDAtTheSecretPromptEndsTheRun(t *testing.T) {
	t.Parallel()
	list, url, kinds := promptSetup(t)
	for _, k := range kinds {
		if !k.secret {
			continue
		}
		for _, tc := range []struct {
			name, keys string
			exit       int
			says       string
		}{
			{"Ctrl-D", "\x04", commandspec.ExitUsage, "nothing typed for the "},
			{"Enter", "\r", commandspec.ExitUsage, "nothing typed for the "},
			{"Ctrl-D after text", k.answer + "\x04", 0, ""},
			{"Backspace", k.answer + "x\x7f\r", 0, ""},
			{"Ctrl-C", "\x03", commandspec.ExitInterrupted, "interrupted"},
		} {
			t.Run(k.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				r := runOnPty(t, list, url, ptySetting{}, k.args, tc.keys)
				if r.waited || r.code != tc.exit || !strings.Contains(r.message, tc.says) {
					t.Fatalf("exit %d waited %v message %q, want exit %d %q; transcript %q", r.code, r.waited, r.message, tc.exit, tc.says, r.transcript)
				}
				if strings.Contains(r.transcript, k.answer) && tc.exit != 0 {
					t.Fatalf("the secret was echoed: %q", r.transcript)
				}
			})
		}
	}
}

// ptyRun is one run on a pseudo-terminal: its exit, whether it still
// waited when the test gave up, what the terminal showed and the error
// line's message.
type ptyRun struct {
	code       int
	waited     bool
	transcript string
	message    string
}

// ptyWait is how long a run may take before it counts as waiting.
const ptyWait = 8 * time.Second

// runOnPty runs the testapp binary with stdin, stdout and stderr on a
// pty (or a pipe where the setting says), types keys once the program
// asks (keys "" types nothing), and gives up after ptyWait.
func runOnPty(t *testing.T, list, url string, s ptySetting, args []string, keys string) ptyRun {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	defer func() { _ = ptmx.Close() }()
	cmd := exec.Command(testapp(t), args...)
	cmd.Env = append([]string{"TESTAPP_LIST=" + list, "TESTAPP_URL=" + url, "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "TERM=dumb"}, s.env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var pipeOut strings.Builder
	var inW *os.File
	if s.pipeIn {
		// A pipe nobody writes to: a read from it waits for ever.
		inR, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		inW = w
		defer func() { _ = inR.Close(); _ = inW.Close() }()
		cmd.Stdin = inR
	}
	if s.pipeTo {
		cmd.Stdout = &pipeOut
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = tty.Close()
	var mu sync.Mutex
	var shown strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			mu.Lock()
			shown.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if keys != "" {
		// Type once the question is on the screen and the terminal is
		// set for it.
		deadline := time.Now().Add(ptyWait)
		for time.Now().Before(deadline) {
			mu.Lock()
			asked := strings.Contains(shown.String(), ":") || strings.Contains(shown.String(), "]")
			mu.Unlock()
			if asked {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		_, _ = ptmx.Write([]byte(keys))
	}
	r := ptyRun{}
	select {
	case err = <-done:
	case <-time.After(ptyWait):
		r.waited = true
		_ = cmd.Process.Kill()
		err = <-done
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	r.transcript = shown.String() + pipeOut.String()
	mu.Unlock()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.code = ee.ExitCode()
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			r.code = signalExitBase + int(ws.Signal()) // as a shell shows it
		}
	} else if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(r.transcript, "\n") {
		var e Error
		if i := strings.Index(line, `{"code"`); i >= 0 && json.Unmarshal([]byte(strings.TrimSpace(line[i:])), &e) == nil {
			r.message = e.Message
		}
	}
	return r
}
