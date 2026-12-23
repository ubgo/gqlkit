package commands

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"golang.org/x/term"
)

// noInput reports whether prompting is off, so no confirmation or secret
// prompt may wait: stdin is not a terminal, or the run says it is for a
// program (a flag named JSON: --json, -o json, a command's format flag;
// the app's mask mode, an agent's mode), as on an agent's pseudo-terminal.
// A confirmation is then exit 10 and a secret exit 2 naming its
// --<flag>-stdin, as with no terminal.
func (inv *invocation) noInput() bool {
	return !inv.app.tty(stdin) || inv.did.jsonNamed.Load() || inv.g.json || inv.g.output == commandspec.FormatJSON || inv.forceMask()
}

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
func (inv *invocation) readStdin(input part) (string, error) {
	inv.prompting.Lock()
	defer inv.prompting.Unlock()
	switch inv.stdinTaken {
	case input:
		return inv.stdinText, nil
	case nil:
	default:
		return "", usage("%s and %s both read stdin; pass one of them another way", inv.stdinTaken, input)
	}
	text, err := inv.await(func() (string, error) {
		b, err := io.ReadAll(inv.reader())
		if err != nil {
			return "", usage("%s: cannot read stdin", input)
		}
		return string(b), nil
	})
	if err != nil {
		return "", err
	}
	if err := utf8Text(input, text); err != nil {
		return "", err
	}
	inv.stdinTaken, inv.stdinText = input, text
	inv.seen.text(text)
	return text, nil
}

// utf8Text refuses text that is not UTF-8, naming the input it came from
// and never showing it: JSON carries only UTF-8, and Go's encoder puts
// U+FFFD for every other byte without a word, so another text (another
// password) would be sent. A NUL and a byte order mark are UTF-8, and are
// sent as given.
func utf8Text(input part, s string) error {
	if utf8.ValidString(s) {
		return nil
	}
	return usage("%s is not UTF-8 text; convert it first (text not shown)", input)
}

// emptyFlag refuses a flag given with no text where empty means nothing.
func emptyFlag(flag specText) error {
	return usage("%s is empty: give a value, or leave the flag out", flag)
}

// utf8Var refuses a variable whose text is not UTF-8.
func utf8Var(name string, ok bool) error {
	if ok {
		return nil
	}
	return usage("the variable %s is not UTF-8 text; convert it first (text not shown)", codeName(name))
}

// readSecretPrompt is askSecret, refusing an answer that is not UTF-8.
func (inv *invocation) readSecretPrompt(what part, prompt string, stdinFlag part) (string, error) {
	s, err := inv.askSecret(what, prompt, stdinFlag)
	if err != nil {
		return "", err
	}
	return s, utf8Text(what, s)
}

// askSecret asks for a secret (what: "value") without echo on a
// terminal; without a terminal it fails naming the flag to use.
func (inv *invocation) askSecret(what part, prompt string, stdinFlag part) (string, error) {
	if inv.noInput() {
		return "", usage("no terminal to ask for the %s; pass it with --%s", what, stdinFlag)
	}
	inv.prompting.Lock()
	defer inv.prompting.Unlock()
	inv.ask(prompt)
	f, ok := inv.app.in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		s, err := inv.answer()
		inv.seen.secret(s)
		return s, err
	}
	fd := int(f.Fd())
	before, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	s, err := inv.await(func() (string, error) { return readHidden(fd, f) })
	if inv.ctx.Err() != nil {
		// readHidden still waits in raw mode, and the program ends.
		_ = term.Restore(fd, before)
	}
	inv.endLine()
	inv.seen.secret(s)
	if errors.Is(err, errCtrlC) {
		interruptGroup()
		err = inv.interrupted()
	}
	return s, err
}

// Keys readHidden acts on (the terminal is raw: none of them is turned
// into a signal or an end of input by the terminal).
const (
	keyCtrlC     = 0x03
	keyCtrlD     = 0x04
	keyBackspace = 0x08
	keyCtrlU     = 0x15
	keyDelete    = 0x7f
)

// readHidden reads one line from the terminal fd with nothing shown. In
// line mode with echo off (term.ReadPassword) Ctrl-D on an empty line
// gives a read of nothing, which ReadPassword does not take as the end:
// the prompt kept waiting. Raw mode reads each key: Enter ends the line,
// Ctrl-D (or the end of input) ends it as typed, so Ctrl-D on an empty
// line is an empty answer; Ctrl-C is the interrupt (exit 130), as it is
// everywhere else; Backspace removes the last character and Ctrl-U the
// line.
func readHidden(fd int, r io.Reader) (string, error) {
	old, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer func() { _ = term.Restore(fd, old) }()
	var line []byte
	var b [1]byte
	for {
		n, err := r.Read(b[:])
		if n == 0 {
			if err != nil && !errors.Is(err, io.EOF) {
				return "", unreadAnswer()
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
}

// promptLine asks a question on stderr and reads one line.
func (inv *invocation) promptLine(prompt string) (string, error) {
	inv.prompting.Lock()
	defer inv.prompting.Unlock()
	inv.ask(prompt)
	line, err := inv.answer()
	inv.seen.text(line)
	return strings.TrimSpace(line), err
}

// answer reads the line a prompt asked for. Ctrl-C (and a failed read)
// leaves the cursor after the question (and the terminal's ^C), so the line
// is ended there: the error line then starts on its own.
func (inv *invocation) answer() (string, error) {
	line, err := inv.await(inv.readLine)
	if err != nil {
		inv.endLine()
	}
	return line, err
}

// endLine ends the line the terminal's cursor stands in.
func (inv *invocation) endLine() {
	inv.app.toStderr(func(w io.Writer) { _, _ = fmt.Fprintln(w) })
}

// ask writes a question on the terminal. Its text may hold what the person
// or the API gave (Ctx.Confirm("Delete " + id + "?")), so no character in it
// acts on the terminal.
func (inv *invocation) ask(prompt string) {
	prompt = output.VisibleText(prompt)
	inv.app.toStderr(func(w io.Writer) { _, _ = fmt.Fprint(w, prompt+" ") })
}

// readLine reads a line without its end; the end of input ends one too.
func (inv *invocation) readLine() (string, error) {
	line, err := inv.reader().ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", unreadAnswer()
	}
	return trimNewline(line), nil
}

// unreadAnswer is the error of a prompt whose answer cannot be read: exit
// 2, as an unreadable stdin or file is; nothing was sent.
func unreadAnswer() error {
	return usage("cannot read the answer from the terminal (stdin)")
}

// await runs a read that Ctrl-C ends. Run turns the signal into a
// cancelled context, which a read from stdin does not notice: the program
// would sit there until the person pressed Enter.
func (inv *invocation) await(read func() (string, error)) (string, error) {
	type answer struct {
		text string
		err  error
	}
	if err := inv.ctx.Err(); err != nil {
		return "", err // the read Ctrl-C ended may still hold stdin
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

// readFile reads a file a person named; Ctrl-C ends a read from a pipe
// (<(command)) nobody writes to.
func (inv *invocation) readFile(path string) (string, error) {
	return inv.await(func() (string, error) {
		b, err := os.ReadFile(path)
		return string(b), err
	})
}

// refuseTwoStdinReaders fails when two of a run's inputs would read
// stdin: a secret's --<flag>-stdin, or "-" given to a JSON, input-object
// or file argument (as a flag or a positional word).
func refuseTwoStdinReaders(fs Flags, c *commandspec.Command, positional []*commandspec.Arg, args []string, preset map[string]any) error {
	var readers []specText
	for _, a := range c.Args {
		if _, ok := preset[a.Name]; ok {
			continue
		}
		reads := false
		switch {
		case a.Secret:
			reads = a.Flag != "" && fs.Bool(a.Flag+"-stdin")
		case a.File || a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject:
			if i := slices.Index(positional, a); i >= 0 && i < len(args) {
				words := args[i : i+1]
				if a.Variadic {
					words = args[i:]
				}
				reads = slices.Contains(words, stdinPath)
			}
			if a.Flag != "" && fs.Changed(a.Flag) {
				reads = reads || fs.String(a.Flag) == stdinPath || slices.Contains(fs.Strings(a.Flag), stdinPath)
			}
		}
		if reads {
			readers = append(readers, specText(argLabel(a)))
		}
	}
	if len(readers) > 1 {
		return usage("%s and %s both read stdin; pass one of them another way", readers[0], readers[1])
	}
	return nil
}

// notJSON refuses text that is not JSON, naming the input and the byte
// where it broke, never a character of the text: it may be a secret.
func notJSON(label specText, err error) error {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return usage("%s takes JSON; what it got is not JSON (broken at byte %s, text not shown)", label, figure(syn.Offset))
	}
	return usage("%s takes JSON; what it got is not JSON (text not shown)", label)
}

// readFileArg reads a file argument: a path, "@path", or "-" for stdin.
func (inv *invocation) readFileArg(a *commandspec.Arg, s string) (string, error) {
	if s == stdinPath {
		return inv.readStdin(inv.labelOf(a))
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" {
		s = strings.TrimPrefix(s, ref)
	}
	text, err := inv.readFile(s)
	if err != nil {
		return "", usage("%s: cannot read the file", inv.labelOf(a))
	}
	inv.seen.text(text)
	return text, nil
}

// readRef reads JSON flag text: inline, "@path", a path to an existing
// file (whole-object flags), or "-" for stdin.
func (inv *invocation) readRef(a *commandspec.Arg, s string) (string, error) {
	if s == stdinPath {
		label := inv.labelOf(a)
		if err := inv.admitStart(a, label); err != nil {
			return "", err
		}
		return inv.readStdin(label)
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" && strings.HasPrefix(s, ref) {
		text, err := inv.readFile(strings.TrimPrefix(s, ref))
		if err != nil {
			return "", usage("%s: cannot read the file", inv.labelOf(a))
		}
		inv.seen.text(text)
		return text, nil
	}
	t := strings.TrimSpace(s)
	if a.Kind == commandspec.ArgObject && t != "" && !strings.HasPrefix(t, "{") {
		if text, err := inv.readFile(s); err == nil {
			inv.seen.text(text)
			return text, nil
		}
	}
	return s, nil
}
