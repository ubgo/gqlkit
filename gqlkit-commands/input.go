package commands

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// noInput reports whether prompting is off: stdin is not a terminal.
func (inv *invocation) noInput() bool { return !inv.app.tty(stdin) }

// reader is the one buffered reader over stdin: a second one would miss
// what the first had read ahead.
func (inv *invocation) reader() *bufio.Reader {
	if inv.stdin == nil {
		inv.stdin = bufio.NewReader(inv.app.in)
	}
	return inv.stdin
}

// readStdin reads all of stdin for one input, named as the person gives it
// ("--text", "FILE"). Only one may read stdin per run; asking again for the
// same one gives the same text.
func (inv *invocation) readStdin(input string) (string, error) {
	switch inv.stdinTaken {
	case input:
		return inv.stdinText, nil
	case "":
	default:
		return "", usage("%s and %s both read stdin; pass one of them another way", inv.stdinTaken, input)
	}
	text, err := inv.await(func() (string, error) {
		b, err := io.ReadAll(inv.reader())
		return string(b), err
	})
	if err != nil {
		return "", err
	}
	inv.stdinTaken, inv.stdinText = input, text
	return text, nil
}

// readSecretPrompt asks for a secret (what: "value") without echo on a
// terminal; without a terminal it fails naming the flag to use.
func (inv *invocation) readSecretPrompt(what, prompt, stdinFlag string) (string, error) {
	if inv.noInput() {
		return "", usage("no terminal to ask for the %s; pass it with --%s", what, stdinFlag)
	}
	inv.ask(prompt)
	f, ok := inv.app.in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return inv.answer()
	}
	fd := int(f.Fd())
	before, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	s, err := inv.await(func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
	if inv.ctx.Err() != nil {
		// ReadPassword still waits with echo off, and the program ends.
		_ = term.Restore(fd, before)
	}
	_, _ = fmt.Fprintln(inv.app.errOut)
	return s, err
}

// promptLine asks a question on stderr and reads one line.
func (inv *invocation) promptLine(prompt string) (string, error) {
	inv.ask(prompt)
	line, err := inv.answer()
	return strings.TrimSpace(line), err
}

// answer reads the line a prompt asked for. Ctrl-C leaves the cursor after
// the question (and the terminal's ^C), so the line is ended there: the
// error line then starts on its own.
func (inv *invocation) answer() (string, error) {
	line, err := inv.await(inv.readLine)
	if inv.ctx.Err() != nil {
		_, _ = fmt.Fprintln(inv.app.errOut)
	}
	return line, err
}

func (inv *invocation) ask(prompt string) { _, _ = fmt.Fprint(inv.app.errOut, prompt+" ") }

// readLine reads a line without its end; the end of input ends one too.
func (inv *invocation) readLine() (string, error) {
	line, err := inv.reader().ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return trimNewline(line), nil
}

// await runs a read that Ctrl-C ends. Run turns the signal into a
// cancelled context, which a read from stdin does not notice: the program
// would sit there until the person pressed Enter.
func (inv *invocation) await(read func() (string, error)) (string, error) {
	type answer struct {
		text string
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		text, err := read()
		got <- answer{text, err}
	}()
	select {
	case a := <-got:
		return a.text, a.err
	case <-inv.ctx.Done():
		return "", inv.ctx.Err()
	}
}
