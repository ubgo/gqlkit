package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"golang.org/x/term"
)

// The most a run reads for one input: a wrong stream (/dev/zero) never ends.
const (
	maxAnswer = 4 << 20
	maxInput  = 256 << 20
)

var errTooLong = errors.New("too long")

// prompts is whether the run may ask: stdin is a terminal, and the output is
// not for a program, which an agent's terminal is not known by otherwise.
func (c *Ctx) prompts() bool {
	return c.IsTerminal() && !c.MaskSecrets() && !c.flags.json.on() && c.flags.output.text != "json" && c.flags.format.text != "json"
}

// Confirm asks a yes-or-no question. --yes answers it; without that and
// without a terminal it is exit 10. A dry run asks nothing and says that the
// command would.
func (c *Ctx) Confirm(question string) error {
	if c.DryRun() {
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		c.run.question = question
		return nil
	}
	if c.flags.yes.on() {
		return nil
	}
	refuse := func(why string) error {
		return &Error{Code: CodeConfirmationRequired, Message: question + " " + why, Exit: ExitConfirmationRequired}
	}
	if !c.prompts() {
		if c.flags.yes.name == "" {
			return refuse("There is no terminal to ask.")
		}
		return refuse("There is no terminal to ask: pass --" + c.flags.yes.name + " for yes.")
	}
	c.run.asking.Lock()
	defer c.run.asking.Unlock()
	c.ask(question + " [y/N] ")
	answer, err := c.awaitLine()
	if err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return refuse("The answer was no.")
}

// ask writes a question, with the run's secrets hidden and nothing in it that
// would act on the terminal.
func (c *Ctx) ask(question string) {
	_, _ = fmt.Fprint(c.Stderr, output.Visible(c.run.secrets.hide(question)))
}

// awaitLine reads a line from stdin. At its end without one the terminal gets
// the line break the person did not type.
func (c *Ctx) awaitLine() (string, error) {
	line, err := c.await(func() (string, error) {
		var b []byte
		for len(b) <= maxAnswer {
			x, err := c.run.in.ReadByte()
			if err != nil {
				_, _ = fmt.Fprintln(c.Stderr)
				return string(b), nil
			}
			if x == '\n' {
				return strings.TrimSuffix(string(b), "\r"), nil
			}
			b = append(b, x)
		}
		return "", errTooLong
	})
	if errors.Is(err, errTooLong) {
		return "", usage("the answer is too long")
	}
	return line, err
}

// await is read's result, or the end of the run: a read from a terminal or a
// pipe knows no context.
func (c *Ctx) await(read func() (string, error)) (string, error) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() { text, err := read(); done <- result{text, err} }()
	select {
	case r := <-done:
		return r.text, r.err
	case <-c.run.ctx.Done():
		return "", c.run.ctx.Err()
	}
}

// ReadSecret reads a secret from stdin when fromStdin is true (the value of a
// flag like --key-stdin), else from a prompt that shows nothing typed.
func (c *Ctx) ReadSecret(prompt string, fromStdin bool) (string, error) {
	if fromStdin {
		return c.stdinSecret("the secret")
	}
	if !c.prompts() {
		return "", usage("there is no terminal to ask for a secret: %s", strings.TrimRight(prompt, ": "))
	}
	return c.promptSecret(prompt)
}

// stdinSecret is all of stdin but one last line break. by is what reads it.
func (c *Ctx) stdinSecret(by string) (string, error) {
	text, err := c.readStdin(by, maxAnswer)
	if err != nil {
		return "", err
	}
	text = strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
	c.run.secrets.add(text)
	if strings.TrimSpace(text) == "" {
		return "", usage("%s: stdin is empty", by)
	}
	return text, nil
}

// readStdin is all of stdin, for one reader: two would each get a part.
func (c *Ctx) readStdin(by string, limit int64) (string, error) {
	c.run.asking.Lock()
	defer c.run.asking.Unlock()
	if c.run.inTaken != "" {
		return "", usage("%s and %s both read stdin; give one of them another way", c.run.inTaken, by)
	}
	c.run.inTaken = by
	return c.await(func() (string, error) { return readText(c.run.in, by, limit) })
}

// readText is all of a stream, which must be text: JSON carries UTF-8 only, and
// Go would send another character for every other byte without a word.
func readText(from io.Reader, by string, limit int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(from, limit+1))
	switch {
	case err != nil:
		return "", usage("%s cannot be read: %v", by, err)
	case int64(len(b)) > limit:
		return "", usage("%s is longer than %d bytes", by, limit)
	case !utf8.Valid(b):
		return "", usage("%s is not UTF-8 text; convert it first", by)
	}
	return string(b), nil
}

// promptSecret asks for a secret, which must not be blank.
func (c *Ctx) promptSecret(prompt string) (string, error) {
	c.run.asking.Lock()
	defer c.run.asking.Unlock()
	c.ask(strings.TrimRight(prompt, " ") + " ")
	text, err := c.awaitHidden()
	if err != nil {
		return "", err
	}
	c.run.secrets.add(text)
	switch {
	case strings.TrimSpace(text) == "":
		return "", usage("nothing was typed for: %s", strings.TrimRight(prompt, ": "))
	case !utf8.ValidString(text):
		return "", usage("what was typed is not UTF-8 text")
	}
	return text, nil
}

// awaitHidden reads a line with nothing shown.
func (c *Ctx) awaitHidden() (string, error) {
	f, ok := c.app.opts.Stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return c.awaitLine() // a test's terminal
	}
	fd := int(f.Fd())
	before, err := term.MakeRaw(fd)
	if err != nil {
		return "", usage("the terminal cannot hide what is typed: %v", err)
	}
	restore := func() { _ = term.Restore(fd, before) }
	defer whenKilled(restore)()
	text, err := c.await(func() (string, error) { return readKeys(f) })
	restore()
	_, _ = fmt.Fprintln(c.Stderr)
	switch {
	case errors.Is(err, errCtrlC):
		interruptGroup() // the terminal, being raw, sent no signal
		return "", &Error{Code: CodeInterrupted, Message: "interrupted", Exit: ExitInterrupted}
	case errors.Is(err, errTooLong):
		return "", usage("the answer is too long")
	}
	return text, err
}

var errCtrlC = errors.New("ctrl-c")

// Keys of a raw terminal, which turns none of them into a signal or an edit.
const (
	keyCtrlC     = 0x03
	keyCtrlD     = 0x04
	keyBackspace = 0x08
	keyCtrlU     = 0x15
	keyDelete    = 0x7f
)

// readKeys reads one line, key by key.
func readKeys(r io.Reader) (string, error) {
	var line []byte
	var b [1]byte
	for len(line) <= maxAnswer {
		n, err := r.Read(b[:])
		if n == 0 {
			if err != nil && !errors.Is(err, io.EOF) {
				return "", usage("the terminal cannot be read: %v", err)
			}
			return string(line), nil
		}
		switch b[0] {
		case '\r', '\n', keyCtrlD:
			return string(line), nil
		case keyCtrlC:
			return "", errCtrlC
		case keyBackspace, keyDelete:
			for len(line) > 0 {
				last := line[len(line)-1]
				line = line[:len(line)-1]
				if last&0xC0 != 0x80 {
					break // the first byte of the character
				}
			}
		case keyCtrlU:
			line = line[:0]
		default:
			line = append(line, b[0])
		}
	}
	return "", errTooLong
}
