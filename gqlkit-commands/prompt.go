package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"golang.org/x/term"
)

// The most a run reads for one input: a wrong stream (/dev/zero) never ends.
const (
	maxAnswer = 4 << 20
	maxInput  = 256 << 20
)

var (
	errTooLong = errors.New("too long")
	errNotUTF8 = errors.New("is not UTF-8 text; convert it first")
)

// prompts is whether the run may ask: stdin is a terminal, and the output is
// not for a program, which an agent's terminal is not known by otherwise.
func (c *Ctx) prompts() bool {
	return c.IsTerminal() && !c.MaskSecrets() && !c.flags.json.on() && c.flags.output.text != "json" && c.flags.format.text != "json"
}

// unasked is why prompts says no, after "there ".
func (r *run) unasked() string {
	if r.app.terminal().In {
		return "is no prompt with JSON output or masked secrets"
	}
	return "is no terminal to ask"
}

// Confirm asks a yes-or-no question. --yes answers it; without that and
// without a terminal it is exit 10. A risky command (App.Risky) needs --force
// beside it. A dry run asks nothing and says that the
// command would. Without a yes no change can be sent any more, also where the
// error is dropped; a later question that is answered with yes allows it.
func (c *Ctx) Confirm(question string) (err error) {
	defer func() { c.run.declined.Store(&err) }()
	if c.DryRun() {
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		c.run.question = question
		return nil
	}
	force := &c.flags.force
	if c.flags.yes.on() && (force.name == "" || force.on()) {
		return nil
	}
	refuse := func(why string) error {
		return &Error{Code: CodeConfirmationRequired, Message: question + " " + why, Exit: ExitConfirmationRequired}
	}
	if !c.prompts() {
		why := "There " + c.run.unasked()
		if c.flags.yes.name != "" {
			why += ": pass --" + c.flags.yes.name
			if force.name != "" {
				why += " and --" + force.name
			}
			why += " for yes"
		}
		return refuse(why + ".")
	}
	c.run.asking.Lock()
	defer c.run.asking.Unlock()
	c.pose(question + " [y/N] ")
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

// pose writes a question, with the run's secrets hidden and nothing in it that
// would act on the terminal.
func (c *Ctx) pose(question string) {
	_, _ = fmt.Fprint(c.Stderr, output.Visible(c.run.secrets.hide(question)))
}

// awaitLine reads a line from stdin. At its end without one the terminal gets
// the line break the person did not type.
func (c *Ctx) awaitLine() (string, error) {
	line, err := c.run.await(func() (string, error) {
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
func (r *run) await(read func() (string, error)) (string, error) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var got result
		defer func() { done <- got }()
		defer func() {
			if p := recover(); p != nil {
				got.err = panicked(p) // a reader of the app's
			}
		}()
		got.text, got.err = read()
	}()
	select {
	case got := <-done:
		return got.text, got.err
	case <-r.ctx.Done():
		return "", r.ctx.Err()
	}
}

// ReadSecret reads a secret from stdin when fromStdin is true (the value of a
// flag like --key-stdin), else from a prompt that shows nothing typed.
func (c *Ctx) ReadSecret(prompt string, fromStdin bool) (s Secret, err error) {
	defer func() { s.failed = err }()
	if fromStdin {
		return c.run.stdinSecret("the secret")
	}
	if !c.prompts() {
		return Secret{}, usage("there %s for a secret: %s", c.run.unasked(), strings.TrimRight(prompt, ": "))
	}
	return c.promptSecret(prompt)
}

// stdinSecret is all of stdin but one last line break. by is what reads it.
func (r *run) stdinSecret(by string) (Secret, error) {
	text, err := r.readStdin(by, maxAnswer)
	if err != nil {
		return Secret{}, r.inputError(by, err)
	}
	text = strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
	r.secrets.add(text)
	if strings.TrimSpace(text) == "" {
		return Secret{}, usage("%s: stdin is empty", by)
	}
	return Secret{text: text}, nil
}

// readStdin is all of stdin, for one reader: two would each get a part.
func (r *run) readStdin(by string, limit int64) (string, error) {
	r.asking.Lock()
	defer r.asking.Unlock()
	if r.inTaken != "" {
		return "", usage("%s and %s both read stdin; give one of them another way", r.inTaken, by)
	}
	r.inTaken = by
	return r.await(func() (string, error) { return readText(r.in, limit) })
}

// inputError is why an input could not be read, as exit 2; Ctrl-C stays what
// it is.
func (r *run) inputError(by string, err error) error {
	var e *Error
	if r.ctx.Err() != nil || errors.As(err, &e) {
		return err
	}
	return usage("%s %v", by, err)
}

// readFile is the text of a file, or of stdin for "-". Its errors follow the
// name of the flag.
func (r *run) readFile(path string) (string, error) {
	if path == "-" {
		return r.readStdin("the input", maxInput)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("cannot be read: %w", err)
	}
	defer func() { _ = f.Close() }()
	return r.await(func() (string, error) { return readText(f, maxInput) })
}

// readText is all of a stream, which must be text: JSON carries UTF-8 only, and
// Go would send another character for every other byte without a word.
func readText(from io.Reader, limit int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(from, limit+1))
	switch {
	case err != nil:
		return "", fmt.Errorf("cannot be read: %w", err)
	case int64(len(b)) > limit:
		return "", fmt.Errorf("is longer than %d bytes", limit)
	case !utf8.Valid(b):
		return "", errNotUTF8
	}
	return string(b), nil
}

// promptSecret asks for a secret, which must not be blank. A dry run would not
// show it, and does not ask.
func (c *Ctx) promptSecret(prompt string) (Secret, error) {
	if c.DryRun() {
		return Secret{text: redacted}, nil
	}
	c.run.asking.Lock()
	defer c.run.asking.Unlock()
	c.pose(strings.TrimRight(prompt, " ") + " ")
	text, err := c.awaitHidden()
	if err != nil {
		return Secret{}, err
	}
	c.run.secrets.add(text)
	switch {
	case strings.TrimSpace(text) == "":
		return Secret{}, usage("nothing was typed for: %s", strings.TrimRight(prompt, ": "))
	case !utf8.ValidString(text):
		return Secret{}, usage("what was typed is not UTF-8 text")
	}
	return Secret{text: text}, nil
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
	text, err := c.run.await(func() (string, error) { return readKeys(f) }) // a signal ends it too
	_ = term.Restore(fd, before)
	_, _ = fmt.Fprintln(c.Stderr)
	switch {
	case errors.Is(err, errCtrlC):
		interruptGroup() // the terminal, being raw, sent no signal
		return "", interrupted(syscall.SIGINT)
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
