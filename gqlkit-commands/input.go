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

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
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
func (inv *invocation) readStdin(input part) (string, error) {
	switch inv.stdinTaken {
	case input:
		return inv.stdinText, nil
	case nil:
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
	inv.seen.texts = append(inv.seen.texts, text)
	return text, nil
}

// readSecretPrompt asks for a secret (what: "value") without echo on a
// terminal; without a terminal it fails naming the flag to use.
func (inv *invocation) readSecretPrompt(what part, prompt string, stdinFlag part) (string, error) {
	if inv.noInput() {
		return "", usage("no terminal to ask for the %s; pass it with --%s", what, stdinFlag)
	}
	inv.ask(prompt)
	f, ok := inv.app.in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		s, err := inv.answer()
		inv.seen.texts = append(inv.seen.texts, s)
		return s, err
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
	inv.seen.texts = append(inv.seen.texts, string(s))
	return s, err
}

// promptLine asks a question on stderr and reads one line.
func (inv *invocation) promptLine(prompt string) (string, error) {
	inv.ask(prompt)
	line, err := inv.answer()
	inv.seen.texts = append(inv.seen.texts, line)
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
		return inv.readStdin(specText(argLabel(a)))
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" {
		s = strings.TrimPrefix(s, ref)
	}
	b, err := os.ReadFile(s)
	if err != nil {
		return "", usage("%s: cannot read the file%s", specText(argLabel(a)), userWord(s))
	}
	inv.seen.texts = append(inv.seen.texts, string(b))
	return string(b), nil
}

// readRef reads JSON flag text: inline, "@path", a path to an existing
// file (whole-object flags), or "-" for stdin.
func (inv *invocation) readRef(a *commandspec.Arg, s string) (string, error) {
	if s == stdinPath {
		return inv.readStdin(specText(argLabel(a)))
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" && strings.HasPrefix(s, ref) {
		b, err := os.ReadFile(strings.TrimPrefix(s, ref))
		if err != nil {
			return "", usage("%s: cannot read the file%s", specText(argLabel(a)), userWord(strings.TrimPrefix(s, ref)))
		}
		inv.seen.texts = append(inv.seen.texts, string(b))
		return string(b), nil
	}
	t := strings.TrimSpace(s)
	if a.Kind == commandspec.ArgObject && t != "" && !strings.HasPrefix(t, "{") {
		if b, err := os.ReadFile(s); err == nil {
			inv.seen.texts = append(inv.seen.texts, string(b))
			return string(b), nil
		}
	}
	return s, nil
}
