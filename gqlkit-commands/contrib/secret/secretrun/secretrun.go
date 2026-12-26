// Package secretrun reads the secrets of a command with contrib/secret.
package secretrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode/utf8"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"golang.org/x/term"
)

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
		return checked(flag, secret, err)
	}
	if !given {
		return "", commands.Usage("give the %s on stdin with --%s-stdin", flag, flag)
	}
	b, err := app.ReadStdin(flag + "-stdin")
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
		return "", interrupted
	}
}

var interrupted = commands.Exit(0, commands.CodeInterrupted, "interrupted: nothing was sent")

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
			return "", interrupted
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

// Mask replaces what is at the paths of an answer with ****; null stays null.
// The order of the fields becomes alphabetical. An answer that has rows and
// a path in none of them is an error, and is not shown: a misspelt path would
// show the secret.
func Mask(data json.RawMessage, paths ...string) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	for _, path := range paths {
		found, missed := false, false
		v = mask(v, strings.Split(path, "."), &found, &missed)
		if missed && !found {
			return nil, commands.Exit(0, commands.CodeError, "the answer is not shown: it has no "+path+" to hide")
		}
	}
	return commands.JSON(v)
}

// mask hides what is at the path. Where the answer has another shape, the
// secret may be what stands in its place, so that is hidden too.
func mask(v any, path []string, found, missed *bool) any {
	switch t := v.(type) {
	case nil:
		*found = true
		return nil
	case []any:
		for i, e := range t {
			t[i] = mask(e, path, found, missed)
		}
		return t
	case map[string]any:
		if len(path) > 0 {
			if e, ok := t[path[0]]; ok {
				t[path[0]] = mask(e, path[1:], found, missed)
			} else {
				*missed = true
			}
			return t
		}
	}
	*found = true
	return commands.Mask
}
