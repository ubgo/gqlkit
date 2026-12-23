//go:build !windows

package commands

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The interrupt suite runs the testapp binary and sends it a real SIGINT
// in every phase of a run.

const interruptSDL = `
type Item { key: String! value: String! }
input NoteInput { text: String! }
type Query { items(first: Int, offset: Int): [Item!]! slow: Boolean secretOf(token: String!): Boolean }
type Mutation { drop(id: ID!): Boolean slowDrop(id: ID!): Boolean refill: [Item!]! note(input: NoteInput!): Boolean ask(id: ID!): Boolean }
`

// interruptFormats is a format of every kind; the last is Go code that
// never ends (testapp's stuckFormat). Each list gets its own: generation
// fills their defaults in.
func interruptFormats() map[string]*commandspec.Format {
	return map[string]*commandspec.Format{
		"rows":  {Kind: commandspec.FormatLines, Path: ".key"},
		"env":   {Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: commandspec.KVDotenv},
		"tmpl":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}}\n{{end}}"},
		"stuck": {Kind: commandspec.FormatGo},
	}
}

// interruptItems makes an output of every format far bigger than a pipe.
const interruptItems = 20000

// interruptApp is the suite's list and its server, which answers slow and
// slowDrop only when the test ends.
func interruptApp(t *testing.T) (list string, srv *gqlServer, arrived chan string) {
	t.Helper()
	b := genList(t, interruptSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = interruptFormats()
		m.Field("secretOf").Arg("token").Secret = true
		m.Field("ask").Confirm = &commandspec.Confirm{Message: "Ask {id}?"}
		for field, name := range map[string]string{"slow": "slow", "items": "items", "secretOf": "secret-of", "drop": "drop", "slowDrop": "slow-drop", "refill": "refill", "note": "note", "ask": "ask"} {
			if err := m.Rename(field, name); err != nil {
				return err
			}
		}
		m.Add(&commandspec.Command{Name: "probe watch", Kind: commandspec.KindCustom, Summary: "Watch", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
	list = filepath.Join(t.TempDir(), "list.json")
	if err := os.WriteFile(list, b, 0o600); err != nil {
		t.Fatal(err)
	}
	rows := make([]any, interruptItems)
	for i := range rows {
		rows[i] = map[string]any{"key": "K" + strings.Repeat("x", 20), "value": "v"}
	}
	end := make(chan struct{})
	arrived = make(chan string, 100)
	srv = newGQLServer(t, func(field string, _ map[string]any, _ int) (any, []map[string]any) {
		arrived <- field
		switch field {
		case "slow", "slowDrop":
			<-end
		case "items", "refill":
			return rows, nil
		}
		return true, nil
	})
	t.Cleanup(func() { close(end) }) // before the server closes
	return list, srv, arrived
}

// interruptedRun starts the testapp, waits for its phase, sends SIGINT and
// waits for the end.
type interruptedRun struct {
	args  []string
	shell string   // a command line that runs "$@", for a way to start it
	env   []string // more environment
	stdin bool     // a stdin nobody writes to
	// asked and shown are the phase: the server got this field, and stdout
	// showed something.
	asked  string
	shown  bool
	settle time.Duration
	keep   bool // read stdout on after the signal
}

func (r interruptedRun) run(t *testing.T, list, url string, arrived chan string) (stdout, stderr string, err error) {
	t.Helper()
	argv := append([]string{testapp(t)}, r.args...)
	if r.shell != "" {
		argv = append([]string{"sh", "-c", r.shell, "sh"}, argv...)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append([]string{"TESTAPP_LIST=" + list, "TESTAPP_URL=" + url, "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}, r.env...)
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if r.stdin {
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = in.Close() }()
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stuck := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
	defer stuck.Stop()
	for f := ""; r.asked != "" && f != r.asked; {
		select {
		case f = <-arrived:
		case <-time.After(20 * time.Second):
			t.Fatalf("%v never asked for %s", r.args, r.asked)
		}
	}
	var read []byte
	if r.shown {
		read = make([]byte, 5)
		if _, err := out.Read(read); err != nil {
			t.Fatalf("%v printed nothing: %v %s", r.args, err, errOut.String())
		}
	}
	time.Sleep(r.settle)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if r.keep {
		for buf := make([]byte, 64<<10); ; {
			n, err := out.Read(buf)
			read = append(read, buf[:n]...)
			if err != nil {
				break
			}
		}
	}
	// Without keep nobody reads on: the program ends all the same.
	state, err := cmd.Process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	_ = out.Close()
	_ = cmd.Wait()
	if !state.Success() {
		err = &exec.ExitError{ProcessState: state}
	}
	return string(read), errOut.String(), err
}

// endedBySignal says whether a program ended by SIGINT itself.
func endedBySignal(err error) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGINT
}

// Blind test 6, H56 and H52: once the answer had arrived Ctrl-C did
// nothing: a --jq with no end ran until it was killed, a big table printed
// to its end and exited 0. In every phase of a run one SIGINT ends it at
// once: the error line, code interrupted, and the program ends by the
// signal (End). When a change ran, or may have, the line says so.
func TestInterruptEndsEveryPhase(t *testing.T) {
	t.Parallel()
	list, srv, arrived := interruptApp(t)
	const (
		plain  = "interrupted"
		mayRun = "interrupted; the change was sent and may have run"
		ran    = "interrupted after the change had run"
		settle = 300 * time.Millisecond
	)
	endless := "last(range(1e12))"
	type phase struct {
		name string
		run  interruptedRun
		says string
	}
	phases := []phase{
		{"query sent", interruptedRun{args: []string{"slow"}, asked: "slow"}, plain},
		{"change sent", interruptedRun{args: []string{"slow-drop", "--id", "1"}, asked: "slowDrop"}, mayRun},
		{"raw change sent", interruptedRun{args: []string{"api", "graphql", "--query", `mutation { slowDrop(id: "1") }`}, asked: "slowDrop"}, mayRun},
		{"reading stdin", interruptedRun{args: []string{"note", "--input-json", "-"}, stdin: true, settle: settle}, plain},
		{"reading a secret", interruptedRun{args: []string{"secret-of", "--token-stdin"}, stdin: true, settle: settle}, plain},
		{"reading a document", interruptedRun{args: []string{"api", "graphql", "--file", "-"}, stdin: true, settle: settle}, plain},
		{"jq over a query", interruptedRun{args: []string{"items", "--jq", endless}, asked: "items", settle: settle}, plain},
		{"jq over a change", interruptedRun{args: []string{"drop", "--id", "1", "--jq", endless}, asked: "drop", settle: settle}, ran},
		{"jq over a raw answer", interruptedRun{args: []string{"api", "graphql", "--query", `mutation { drop(id: "1") }`, "--jq", endless}, asked: "drop", settle: settle}, ran},
	}
	for _, f := range []string{"json", "yaml", "table", "rows", "env", "tmpl", "stuck"} {
		// Nobody reads on: the program stands in a write to a full pipe.
		phases = append(phases,
			phase{"printing " + f, interruptedRun{args: []string{"items", "-o", f}, asked: "items", shown: true, settle: settle}, plain},
			phase{"printing a change " + f, interruptedRun{args: []string{"refill", "-o", f}, asked: "refill", shown: true, settle: settle}, ran})
	}
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{"a JSON file": {"note", "--input-json", "@" + pipe}, "an object's path": {"note", "--input-json", pipe}, "a document's file": {"api", "graphql", "--file", pipe}} {
		phases = append(phases, phase{"reading " + name, interruptedRun{args: args, settle: settle}, plain})
	}
	for _, p := range phases {
		_, stderr, err := p.run.run(t, list, srv.url, arrived)
		var e Error
		if json.Unmarshal([]byte(stderr), &e) != nil || e.Code != commandspec.CodeInterrupted || e.Exit != commandspec.ExitInterrupted || e.Message != p.says {
			t.Errorf("%s: stderr %q, want interrupted, 130 and %q", p.name, stderr, p.says)
		}
		if !endedBySignal(err) {
			t.Errorf("%s: ended with %v, want the signal", p.name, err)
		}
		p.run.env = []string{"TESTAPP_EXIT=1"}
		if p.name != "query sent" && p.name != "printing table" {
			continue
		}
		// App.Run itself gives 130: an app's own code goes on after it.
		var ee *exec.ExitError
		if _, _, err := p.run.run(t, list, srv.url, arrived); !errors.As(err, &ee) || ee.ExitCode() != commandspec.ExitInterrupted {
			t.Errorf("%s: App.Run gave %v, want exit 130", p.name, err)
		}
	}
}

// Blind test 6, H56: Go code of the app that ends itself after a Ctrl-C (a
// watch that prints its summary) still prints and gives its own exit.
func TestInterruptedHandlerStillPrints(t *testing.T) {
	t.Parallel()
	list, srv, arrived := interruptApp(t)
	stdout, stderr, err := interruptedRun{args: []string{"probe", "watch"}, shown: true, settle: 100 * time.Millisecond, keep: true}.run(t, list, srv.url, arrived)
	if err != nil || !strings.HasSuffix(stdout, `{"seen":3}`+"\n") || stderr != "" {
		t.Errorf("ended with %v, printed %q, %q", err, stdout, stderr)
	}
}

// Blind test 6, H62: a shell starts a script's background job with SIGINT
// ignored, so the Ctrl-C at the terminal is not for it; the runner listened
// all the same and ended the job. An ignored SIGINT stays ignored in every
// phase.
func TestIgnoredInterruptStaysIgnored(t *testing.T) {
	t.Parallel()
	list, srv, arrived := interruptApp(t)
	for name, r := range map[string]interruptedRun{
		"computing": {args: []string{"items", "--jq", "last(range(3e6))"}, asked: "items"},
		"printing":  {args: []string{"items", "-o", "table"}, asked: "items", shown: true},
	} {
		r.shell, r.keep = `trap "" INT; exec "$@"`, true
		if stdout, stderr, err := r.run(t, list, srv.url, arrived); err != nil || stdout == "" || stderr != "" {
			t.Errorf("%s: ended with %v, %d bytes, %q; want its answer and exit 0", name, err, len(stdout), stderr)
		}
	}
}

// Blind test 6, H52: bash goes on with a loop when a program exits with 130
// as a number, so one Ctrl-C stopped one delete and the next were sent. On
// a terminal the loop ends with the run, in every phase.
func TestInterruptEndsABashLoop(t *testing.T) {
	t.Parallel()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	list, srv, arrived := interruptApp(t)
	for name, c := range map[string]struct{ line, field string }{
		"sent":    {`"$APP" slow-drop --id $i`, "slowDrop"},
		"running": {`"$APP" drop --id $i --jq 'last(range(1e12))'`, "drop"},
		"asking":  {`"$APP" ask --id $i`, ""},
		"secret":  {`"$APP" secret-of`, ""},
	} {
		ptmx, tty, err := pty.Open()
		if err != nil {
			t.Skipf("no pseudo-terminal: %v", err)
		}
		before := len(srv.requests())
		cmd := exec.Command(bash, "-c", "for i in 1 2 3; do "+c.line+"; done; echo DONE")
		cmd.Env = []string{"APP=" + testapp(t), "TESTAPP_LIST=" + list, "TESTAPP_URL=" + srv.url, "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "TERM=dumb"}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_ = tty.Close()
		stuck := time.AfterFunc(20*time.Second, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		var shown strings.Builder
		asks := make(chan struct{})
		read := make(chan struct{})
		go func() {
			defer close(read)
			for buf := make([]byte, 4096); ; {
				n, err := ptmx.Read(buf)
				before := shown.Len()
				shown.Write(buf[:n])
				if before == 0 && n > 0 {
					close(asks)
				}
				if err != nil {
					return
				}
			}
		}()
		if c.field == "" {
			<-asks
		} else {
			for <-arrived != c.field { //nolint:revive // waits for the phase
			}
		}
		time.Sleep(300 * time.Millisecond)
		_, _ = ptmx.Write([]byte{keyCtrlC})
		err = cmd.Wait()
		stuck.Stop()
		<-read
		_ = ptmx.Close()
		if !endedBySignal(err) || strings.Contains(shown.String(), "DONE") {
			t.Errorf("%s: the loop went on (%v): %q", name, err, shown.String())
		}
		if sent := len(srv.requests()) - before; c.field != "" && sent != 1 || c.field == "" && sent != 0 {
			t.Errorf("%s: %d requests were sent", name, sent)
		}
	}
}
