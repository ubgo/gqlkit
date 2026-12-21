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

// readStdin reads all of stdin for one flag. Only one flag may read stdin
// per run.
func (inv *invocation) readStdin(flag string) (string, error) {
	if inv.stdinTaken != "" && inv.stdinTaken != flag {
		return "", usage("--%s and --%s both read stdin; pass one of them another way", inv.stdinTaken, flag)
	}
	inv.stdinTaken = flag
	b, err := io.ReadAll(inv.app.in)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// readSecretPrompt asks for a secret (what: "value") without echo on a
// terminal; without a terminal it fails naming the flag to use.
func (inv *invocation) readSecretPrompt(what, prompt, stdinFlag string) (string, error) {
	if inv.noInput() {
		return "", usage("no terminal to ask for the %s; pass it with --%s", what, stdinFlag)
	}
	fmt.Fprint(inv.app.errOut, prompt+" ")
	if f, ok := inv.app.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(inv.app.errOut)
		return strings.TrimSpace(string(b)), err
	}
	line, err := bufio.NewReader(inv.app.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// promptLine asks a question on stderr and reads one line.
func (inv *invocation) promptLine(prompt string) (string, error) {
	fmt.Fprint(inv.app.errOut, prompt+" ")
	line, err := bufio.NewReader(inv.app.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
