// Package secretrun reads the secrets of a command with contrib/secret.
package secretrun

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"golang.org/x/term"
)

// CodeInterrupted is the error code of Ctrl-C at the prompt: exit 130, or what
// App.ExitCodes gives it.
const CodeInterrupted = "interrupted"

// Mask is what a secret is shown as.
const Mask = "****"

// Secret is sent as its text and shown as the Mask: Go's log/slog and the
// question of contrib/confirm ask it for its LogValue.
type Secret string

// LogValue is the Mask.
func (Secret) LogValue() slog.Value { return slog.StringValue(Mask) }

// Variable is a secret as the variable of a request. A dry run prints the
// variables and sends nothing, so there it is the Mask.
func Variable(cmd *cobra.Command, secret string) any {
	if commands.DryRun(cmd) {
		return Mask
	}
	return Secret(secret)
}

// Read reads the secret of a flag: hidden from the person's terminal, else
// all of stdin, which needs --<flag>-stdin (given), so that no command waits
// on a pipe nobody meant. One line end at the end is not part of it.
func Read(app *commands.App, flag string, given bool) (string, error) {
	if app.Terminal(app.In()) {
		if !app.Terminal(app.Err()) {
			return "", commands.Usage("the %s is typed at a prompt on stderr, and that is no terminal: pipe it into --%s-stdin, or leave stderr on the terminal", flag, flag)
		}
		_, _ = fmt.Fprintf(app.Err(), "%s (hidden): ", flag)
		secret, err := typed(app.In())
		_, _ = fmt.Fprintln(app.Err())
		if errors.Is(err, errInterrupted) {
			err = commands.Exit(cmp.Or(app.ExitCodes[CodeInterrupted], 130), CodeInterrupted, err.Error())
		}
		return checked(flag, secret, err)
	}
	if !given {
		return "", commands.Usage("give the %s on stdin with --%s-stdin", flag, flag)
	}
	b, err := app.ReadStdin(flag + "-stdin")
	var twice *commands.Error
	if errors.As(err, &twice) {
		err = commands.Usage("%s (secrets can be typed on a terminal, one after the other)", twice.Message)
	}
	return checked(flag, strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), err)
}

// checked refuses an empty secret (the program before the pipe failed, and
// nobody means to replace a secret with nothing), and one JSON cannot carry.
func checked(flag, secret string, err error) (string, error) {
	switch {
	case err != nil:
	case secret == "":
		err = commands.Usage("the %s given is empty: nothing was sent", flag)
	case !utf8.ValidString(secret):
		err = commands.Usage("the %s given is not UTF-8 text: nothing was sent", flag)
	}
	return secret, err
}

// typed reads one line that a person types, without showing it. However it
// ends, Ctrl-C included, the terminal shows again what is typed.
func typed(in io.Reader) (string, error) {
	enter := byte('\n')
	f, ok := in.(*os.File)
	if ok = ok && term.IsTerminal(int(f.Fd())); ok {
		before, err := term.MakeRaw(int(f.Fd()))
		if err != nil {
			return "", err
		}
		defer func() { _ = term.Restore(int(f.Fd()), before) }()
		enter = '\r'
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stop)
	type result struct {
		line string
		err  error
	}
	read := make(chan result, 1)
	go func() {
		line, err := readLine(in, enter)
		read <- result{line, err}
	}()
	select {
	case r := <-read:
		// What is left of a paste would end in the shell, seen and run.
		if ok && more(f) && r.err == nil {
			return "", commands.Usage("several lines were pasted, and the prompt takes one: nothing was sent, give the text on stdin")
		}
		return r.line, r.err
	case <-stop:
		return "", errInterrupted
	}
}

var errInterrupted = errors.New("interrupted: nothing was sent")

// readLine reads byte by byte, since what follows the line is for the next
// question. A raw terminal leaves the keys that edit it to the program. A
// wrong key is refused at the end of the line: who types blind goes on, and
// the rest would end in the shell.
func readLine(in io.Reader, enter byte) (string, error) {
	var line []byte
	wrong := false
	for key := make([]byte, 1); ; {
		n, err := in.Read(key)
		switch raw := enter == '\r'; {
		case n == 0 && errors.Is(err, io.EOF), n == 1 && (key[0] == enter || key[0] == '\n' || raw && key[0] == 4): // Ctrl-D
			if wrong {
				return "", commands.Usage("a control key was typed into the hidden text: nothing was sent, type it again, or give it on stdin")
			}
			return strings.TrimSuffix(string(line), "\r"), nil
		case n == 0 && err != nil:
			return "", err
		case n == 0:
		case raw && key[0] == 3: // Ctrl-C
			return "", errInterrupted
		case raw && (key[0] == 8 || key[0] == 127): // Backspace
			_, size := utf8.DecodeLastRune(line)
			line = line[:len(line)-size]
		case raw && key[0] == 21: // Ctrl-U
			line, wrong = nil, false
		case raw && key[0] < ' ': // it would become part of the secret, unseen
			wrong = true
		default:
			line = append(line, key[0])
		}
	}
}
