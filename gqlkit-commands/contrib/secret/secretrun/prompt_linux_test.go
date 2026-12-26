package secretrun

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"testing"
	"time"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"golang.org/x/sys/unix"
)

// pty is a new terminal: what is written to master is typed into tty.
func pty(t *testing.T) (master, tty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no pty here:", err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err = errors.Join(err, unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0)); err != nil {
		t.Fatal(err)
	}
	if tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}
	return master, tty
}

// TestHiddenPrompt (24): however the prompt ends, the terminal echoes again.
func TestHiddenPrompt(t *testing.T) {
	for _, c := range []struct {
		name, typed string
		signal      syscall.Signal
		want        string
		exit        int
	}{
		{"enter", "sek\r", 0, "sek", 0},
		{"backspace", "se\u00e4\x7fk\r", 0, "sek", 0},
		{"clear the line", "wrong\x15sek\r", 0, "sek", 0},
		{"ctrl-c", "se\x03", 0, "", 130},
		{"ctrl-d", "\x04", 0, "", 0},
		{"ctrl-d after text", "sek\x04", 0, "sek", 0},
		{"ctrl-w", "se\x17\r", 0, "", 2},
		{"ctrl-z", "se\x1a\r", 0, "", 2},
		{"ctrl-backslash", "se\x1c\r", 0, "", 2},
		{"an arrow key", "se\x1b[D\r", 0, "", 2},
		{"a paste with an arrow key", "hun\x1b[Dter2;echo RAN\n", 0, "", 2},
		{"a key, and the line cleared", "se\x1b[D\x15sek\r", 0, "sek", 0},
		{"a paste with ctrl-c", "hun\x03ter2\n", 0, "", 130},
		{"a paste with a key and more lines", "hun\x17\nter2\nmore\n", 0, "", 2},
		{"a tab", "s\tk\r", 0, "", 2},
		{"a paste of lines", "one\rtwo\r", 0, "", 2},
		{"a paste of lines, ending without one", "-----BEGIN\nabc", 0, "", 2},
		{"a paste with an answer", "one\ny\n", 0, "", 2},
		{"terminated", "se", syscall.SIGTERM, "", 130},
	} {
		t.Run(c.name, func(t *testing.T) {
			master, tty := pty(t)
			type result struct {
				text string
				err  error
			}
			got := make(chan result, 1)
			go func() {
				text, err := Read(&commands.App{Stdin: tty, Stderr: io.Discard, IsTerminal: func(any) bool { return true }}, "key", true)
				got <- result{text, err}
			}()
			time.Sleep(100 * time.Millisecond) // the prompt is up
			_, _ = master.WriteString(c.typed)
			if c.signal != 0 {
				_ = syscall.Kill(os.Getpid(), c.signal)
			}
			select {
			case r := <-got:
				var e *commands.Error
				if errors.As(r.err, &e) && (e.Code == commands.CodeInterrupted) != (c.exit == 130) || r.text != c.want || c.want == "" && r.err == nil {
					t.Errorf("%q %v", r.text, r.err)
				}
			case <-time.After(2 * time.Second):
				t.Error("the prompt still waits")
			}
			if state, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS); err != nil || state.Lflag&unix.ECHO == 0 {
				t.Errorf("the terminal does not echo: %v", err)
			}
			if c.signal == 0 && more(tty) {
				t.Error("a part of what was typed is left for the shell")
			}
		})
	}
}

// TestTypedOnAfterKey: who types blind goes on after a wrong key: all of it is
// taken, up to Enter, and none of it ends in the shell.
func TestTypedOnAfterKey(t *testing.T) {
	master, tty := pty(t)
	got := make(chan error, 1)
	go func() {
		_, err := Read(&commands.App{Stdin: tty, Stderr: io.Discard, IsTerminal: func(any) bool { return true }}, "key", true)
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	for _, key := range "Corr\tectHorse9" {
		_, _ = master.WriteString(string(key))
		time.Sleep(70 * time.Millisecond)
	}
	select {
	case err := <-got:
		t.Fatalf("it ended before Enter: %v", err)
	default:
	}
	_, _ = master.WriteString("\r")
	if err := <-got; err == nil || more(tty) {
		t.Errorf("%v, or a part is left", err)
	}
}
