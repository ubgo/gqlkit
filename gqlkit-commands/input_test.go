package commands

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// inputInv is a run whose stdin is in, on a terminal.
func inputInv(ctx context.Context, in io.Reader) *invocation {
	return newInvocation(&App{limits: defaultLimits, now: time.Now, list: &commandspec.List{}, in: in, errOut: io.Discard, pipe: &closedOut{w: io.Discard}, opts: Options{Terminal: &Terminal{In: true}}}, ctx)
}

// TestCtrlCEndsARead (regression): Ctrl-C cancels the run's context, which
// a read from the terminal does not notice; at a prompt nothing happened
// until the person pressed Enter.
func TestCtrlCEndsARead(t *testing.T) {
	t.Parallel()
	for name, read := range map[string]func(inv *invocation) (string, error){
		"confirmation": func(inv *invocation) (string, error) { return "", inv.askYes("Drop it?", nil) },
		"secret": func(inv *invocation) (string, error) {
			return inv.readSecretPrompt(secretWhat, secretPrompt, secretFlag)
		},
		"all of stdin": func(inv *invocation) (string, error) { return inv.readStdin(specText("--text"), 1<<10) },
	} {
		in, w := io.Pipe() // never written: nobody types
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { _, err := read(inputInv(ctx, in)); done <- err }()
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: still waiting after Ctrl-C", name)
		}
		_ = w.Close()
	}
}

// TestPromptsShareStdin: two prompts, and then the rest, each get their own
// part of the input; the second prompt used to find it empty.
func TestPromptsShareStdin(t *testing.T) {
	t.Parallel()
	inv := inputInv(context.Background(), strings.NewReader("first \r\nyes\nthe\nrest\n"))
	if s, err := inv.readSecretPrompt(secretWhat, secretPrompt, secretFlag); s != "first " || err != nil {
		t.Errorf("secret %q, %v", s, err)
	}
	if err := inv.askYes("Sure?", nil); err != nil {
		t.Errorf("confirmation: %v", err)
	}
	for range 2 {
		if s, err := inv.readStdin(specText("--text"), 1<<10); s != "the\nrest\n" || err != nil {
			t.Errorf("stdin %q, %v", s, err)
		}
	}
	if _, err := inv.readStdin(specText("FILE"), 1<<10); err == nil || !strings.Contains(err.Error(), "--text and FILE both read stdin") {
		t.Errorf("a second reader: %v", err)
	}
}

// TestAnswerCannotReachTheShell (regression): the shell style wrote any key
// as it came, so eval "$(acme env)" ran a command from the server's data,
// and a table cell with a line break or an escape code broke the terminal.
func TestAnswerCannotReachTheShell(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Pair { key: String! value: String! } type Query { pairs: [Pair!]! }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = map[string]*commandspec.Format{"shell": {Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: commandspec.KVShell}}
		return nil
	}))
	name := decodeList(t, list).Commands[0].Name
	e := newEnv(t, list)
	e.fake.on("pairs", `[{"key":"A","value":"1"},{"key":"B=1; rm -rf ~; C","value":"2"}]`)
	r := e.run("", append(strings.Fields(name), "-o", "shell")...)
	if r.code != commandspec.ExitOutputFailed || r.stdout != "" || !strings.Contains(r.stderr, "is not a name the shell style can write") {
		t.Errorf("shell: exit %d, printed %q, %s", r.code, r.stdout, r.stderr)
	}
	e.fake.on("pairs", `[{"key":"A\u001b[2J","value":"one\ntwo\tthree"}]`)
	r = e.run("", append(strings.Fields(name), "-o", "table")...)
	if want := "KEY   VALUE\nA[2J  one two three\n"; r.stdout != want {
		t.Errorf("table: %q, want %q", r.stdout, want)
	}
}

// secretWhat and secretFlag name the prompted secret in these tests.
const (
	secretWhat   specText = "password"
	secretFlag   specText = "password-stdin"
	secretPrompt          = "Password: "
)
