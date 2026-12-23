package commands

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The error stage. Every failure of a run leaves through one exit point,
// errorLine, and its files (errors.go, errors_text.go) are the only ones
// that build an error line or write one (or a note) to stderr. Its
// contract:
//
//   - The runner's own messages are built only by usage, internal and
//     failure from a constant format (%s verbs only) and parts: specText (a
//     name from the command list or the runner's code: a command, flag,
//     argument or field path, a kind, a format the list defines), figure and
//     the typed names userWord, typedFlag and typedPath (an unknown command,
//     flag or help topic a person typed, named back only when it looks like
//     a command name, lower-case letters, digits and hyphens up to 32 long,
//     and errorLine finds no value of the run of that word: known.mayEcho).
//     A word typed where a value goes is never a part.
//     The compiler refuses any other part, and TestErrorsHaveOneSanitiser
//     refuses an Error built elsewhere, a format that is not a constant, a
//     specText made from something that is not a name, and a write to
//     stderr outside the stage.
//   - Text the runner did not write and whose shape it knows (pflag's and
//     cobra's command-line errors, gojq's reasons) never reaches a message
//     as it is: flagFailure, argsFailure and jqReason say what went wrong
//     from those parts, keeping of gojq's words only command-shaped ones.
//   - Text the app or the API wrote (an Exit or *Error message, any other
//     error of a handler, hook, Sender or Value, a GraphQL error's message,
//     a resolver's NotFound with its values filled in, an output format's
//     reason) is kept, but errorLine replaces in it every value the run
//     saw (seen), whatever its shape: each argv value and its pieces (not
//     the command path's names or flag names), what stdin, a file or a
//     prompt gave, and every value of the variables sent and the answers
//     got or printed, each also JSON-escaped and URL-encoded. Its code is
//     kept as given.
//   - Every line, the runner's own too, loses every secret the run knows
//     (a secret argument from stdin or a prompt, a secret field of the
//     variables at any depth, a value under a secret answer field), first
//     and wherever it stands.

// Error is a failure with its exit code, written as one JSON line on
// stderr. Message never holds a secret: no variables, headers or bodies.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Exit    int    `json:"exit"`
	// Path is the GraphQL error's path to the field that failed: field
	// names (string) and list indexes (float64 as decoded from JSON).
	Path      []any  `json:"path,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	// own marks a message the runner built from parts (usage, internal,
	// failure): format and parts, which errorLine builds again, naming a
	// typed word back only when no value of the run is that word.
	own    bool
	format string
	parts  []part
}

func (e *Error) Error() string { return e.Message }

// Exit returns an error with an exit code, a code and a message, for a
// custom command's handler. The message is the app's: the error line
// keeps it, with any value of the run's command line, input or answers
// replaced.
func Exit(code int, errCode, msg string) error {
	return &Error{Code: errCode, Message: msg, Exit: code}
}

// part is one piece of a runner message that is not its format. Only the
// types of this file are parts.
type part interface{ partText() string }

// specText is a name from the command list or the runner's or app's Go
// code (never a value a person gave): a command, flag, argument or field
// path, a kind, a format the list defines.
type specText string

func (s specText) partText() string { return string(s) }

// field is the path of a field under s (input.shelves).
func (s specText) field(name specText) specText { return s + "." + name }

// index is the path of a list item of s (input.shelves[0]).
func (s specText) index(i int) specText { return s + specText("["+strconv.Itoa(i)+"]") }

// figure is a number in a message: a count, an index, a byte offset.
type figure int

func (n figure) partText() string { return strconv.Itoa(int(n)) }

// userWord is a word a person typed where a command name goes (an unknown
// command, a help topic). It is named back, quoted after a space, only
// when it looks like a command name, and errorLine withholds it when the
// run also has it as a value (known.mayEcho); any other word gives "", so
// it never shows. A word typed where a value goes is never a part.
type userWord string

func (w userWord) partText() string {
	if !commandWordShape.MatchString(string(w)) {
		return ""
	}
	return fmt.Sprintf(" %q", string(w))
}

func (w userWord) typedWords() []string { return []string{string(w)} }
func (w userWord) withheld() part       { return userWord("") }
func (w userWord) asValue() int         { return 1 }

// answerKey is a key of an answer that the request did not ask for: the
// server's text, so it is named (in brackets) only when it looks like a
// field's name and no value of the run is that word.
type answerKey string

func (a answerKey) partText() string {
	if !fieldNameShape.MatchString(string(a)) {
		return ""
	}
	return " (" + string(a) + ")"
}

func (a answerKey) typedWords() []string { return []string{string(a)} }
func (a answerKey) withheld() part       { return answerKey("") }
func (a answerKey) asValue() int         { return 0 }

// fieldNameShape is what a GraphQL field's name looks like, at most 40
// long.
var fieldNameShape = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,39}$`)

// commandWordShape is what a command name looks like: lower-case letters,
// digits and hyphens, starting with a letter, at most 32 long. Such a
// word may be named back; it is the only kind of typed word that may.
var commandWordShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// joined is names from the list or the code joined by sep.
func joined(names []string, sep string) specText { return specText(strings.Join(names, sep)) }

// joinedTexts is specTexts joined by sep.
func joinedTexts(texts []specText, sep string) specText {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = string(t)
	}
	return specText(strings.Join(out, sep))
}

// compose fills format's %s verbs with the parts' text.
func compose(format string, parts []part) string {
	args := make([]any, len(parts))
	for i, p := range parts {
		args[i] = p.partText()
	}
	return fmt.Sprintf(format, args...)
}

// codeName is a name the app's Go code passed (Ctx.Call's command and
// variable names, a Hook's or Format's name): not checked against the
// list, so a message that holds one is scrubbed as the app's text is.
type codeName string

func (n codeName) partText() string { return string(n) }

// failure is a runner error with its code and exit.
func failure(code string, exit int, format string, parts ...part) *Error {
	own := true
	for _, p := range parts {
		if _, ok := p.(codeName); ok {
			own = false
		}
	}
	return &Error{Code: code, Message: compose(format, parts), Exit: exit, own: own, format: format, parts: parts}
}

// usage is an exit-2 error.
func usage(format string, parts ...part) *Error {
	return failure(commandspec.CodeUsage, commandspec.ExitUsage, format, parts...)
}

// internal is a mistake in the app's Go code, not in what the person typed:
// a command, value or variable name the list does not have.
func internal(format string, parts ...part) *Error {
	return failure(commandspec.CodeInternal, commandspec.ExitAPIError, errPrefix+format, parts...)
}

// foreign is an error whose message the app or the API wrote; errorLine
// replaces the run's values in it.
func foreign(code string, exit int, msg string) *Error {
	return &Error{Code: code, Message: msg, Exit: exit}
}

// errPrefix starts the messages meant for the app's author.
const errPrefix = "gqlkit-commands: "

// exitError is returned by PassExit: it carries a child's exit code and
// prints nothing, since the child already spoke on stderr.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// signalExitBase is what a shell adds to the number of the signal that
// ended a program.
const signalExitBase = 128

// PassExit turns a child process's *exec.ExitError into the same exit code
// of the app, silently (a child killed by signal n gives 128+n, as in a
// shell); nil stays nil and other errors are returned as they are (a
// program that could not start is exit 2 by the caller's choice).
func PassExit(err error) error {
	if err == nil {
		return nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return &exitError{code: signalExitBase + int(ws.Signal())}
		}
		return &exitError{code: ee.ExitCode()}
	}
	return err
}

// SilentExit ends the command with code and prints nothing: for a command
// that ran a program which already reported on stderr.
func SilentExit(code int) error { return &exitError{code: code} }

// errorLine is the exit point: it turns a run's error into the error line
// (nil for a silent child exit) and the exit code. A message the runner
// built from parts is built again with each typed name named back only
// when known.mayEcho allows it; any other is the app's, the server's or a
// library's (an error that is no *Error, a jq failure in it said in
// jqReason's words) and has every value of the run replaced. Every line
// has every secret replaced, whatever its shape.
func (inv *invocation) errorLine(err error) (*Error, int) {
	var ce *exitError
	if errors.As(err, &ce) {
		return nil, ce.code
	}
	var e *Error
	if !errors.As(err, &e) {
		e = foreign(commandspec.CodeAPIError, commandspec.ExitAPIError, libraryText(err))
	}
	line := *e
	k := inv.seen.known(inv.secretAnswerKeys(), inv.formatNames())
	if line.own && line.format != "" {
		line.Message = compose(line.format, k.named(line.parts))
	}
	line.Message = k.scrub(line.Message, line.own)
	return &line, line.Exit
}

// libraryText is the message of an error that is no *Error: its text,
// with a jq failure in it said in jqReason's words (gojq quotes values).
func libraryText(err error) string {
	msg := err.Error()
	var je *jqx.Error
	if errors.As(err, &je) {
		msg = strings.Replace(msg, je.Error(), "jq: "+jqReason(je).partText(), 1)
	}
	return msg
}

// writeErrorLine writes the error line: a short human line first when
// stderr is a terminal, then always one JSON line.
func (a *App) writeErrorLine(e *Error, human bool) {
	if human {
		_, _ = fmt.Fprintf(a.errOut, "%s: %s\n", a.root.Name(), output.Printable(e.Message))
	}
	_ = output.WriteJSONLine(a.errOut, e)
}

// note writes a note of the runner (not an error) on stderr, built as a
// runner message is.
func (inv *invocation) note(format string, parts ...part) {
	_, _ = fmt.Fprintln(inv.app.errOut, compose(format, parts))
}

// panicked is the error of a run the app's code panicked in: an app bug,
// code internal, exit 1; the panic's value is not shown.
func panicked() *Error {
	return internal("the app's code panicked (a bug in the app; the panic's value and stack are not shown)")
}

// interrupted is the error of a run Ctrl-C ended (exit 130).
func interrupted() *Error {
	return failure(commandspec.CodeInterrupted, commandspec.ExitInterrupted, "interrupted")
}

// underPrefix is err under a code and exit of the runner's, with the
// runner's prefix before its message: an *Error keeps whether its message
// is the runner's own; any other error's text is the app's or a
// library's (scrubbed, a jq failure said in jqReason's words).
func underPrefix(code string, exit int, prefix specText, err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		out := &Error{Code: code, Exit: exit, Message: string(prefix) + e.Message, own: e.own, parts: e.parts}
		if e.format != "" {
			out.format = strings.ReplaceAll(string(prefix), "%", "%%") + e.format
		}
		return out
	}
	return foreign(code, exit, string(prefix)+libraryText(err))
}

// confirmRefused is an exit-10 error: a confirmation was not given.
func confirmRefused(format string, parts ...part) *Error {
	return failure(commandspec.CodeConfirmationRequired, commandspec.ExitConfirmationRequired, format, parts...)
}
