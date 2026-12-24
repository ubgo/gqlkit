package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The error stage. Every failure of a run leaves through one exit point,
// errorLine, and its files (errors*.go) are the only ones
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
//   - Text the app, the API or a library wrote is a part too, a foreign
//     one: an Exit or *Error message, any other error of a handler, hook,
//     Sender or Value, a GraphQL error's message, an app name (codeName), a
//     server's address (hostText), a document's operations (documentText,
//     which loses its secrets alone). errorLine cleans each foreign part on
//     its own: every value the run saw (seen) is replaced in it, whatever
//     its shape: each argv value and its pieces (not the command path's
//     names or flag names), what stdin, a file or a prompt gave, and every
//     value of the variables sent and the answers got or printed, each
//     also JSON-escaped and URL-encoded. A secret among them is found in
//     every common encoding, in any case and cut short (errors_hide.go).
//   - An error of a library with text of the runner's inside (a jq
//     failure, a format's reason, HTTPSender's transport failure) is split
//     by errorText: the runner's words stay the runner's, whatever stands
//     around them is foreign.
//   - The other fields of the line are foreign too, and lose every secret.
//     Each name of path and requestId are judged as tokens (known.token),
//     whole. A script branches on the code, so one of a code's shape keeps
//     a word the person also typed (known.code). A code the runner or the
//     list knows, a field of the documents sent and a list index are
//     names, and stay whatever the run's values are.
//   - The runner's own words and names are never touched: they hold no
//     value of the run, so a run whose id is "the" reads as any other.

// Error is a failure with its exit code, written as one JSON line on
// stderr. The line never holds a secret the run knows: a secret argument or
// answer field, a header or URL credential HTTPSender sent, a value given
// to MarkSecret.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Exit    int    `json:"exit"`
	// Path is the GraphQL error's path to the field that failed: field
	// names (string) and list indexes (float64 as decoded from JSON).
	Path      []any  `json:"path,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	// said is the message as the runner built it (usage, internal,
	// failure, foreign), which errorLine builds again with its foreign
	// parts cleaned; the zero value for an Error the app made.
	said text
	// lacks is the value this error says is not set, nil for another error:
	// the argument it was for adds its own ways to give it (orItself).
	lacks *lackedValue
}

// text is a message as a constant format and its parts.
type text struct {
	format string
	parts  []part
}

// String is the message as it is, nothing cleaned.
func (t text) String() string { return compose(t.format, t.parts) }

// notOwn is what t says in words not the runner's own, or a person typed.
func (t text) notOwn() string {
	var out []string
	for _, p := range t.parts {
		switch p := p.(type) {
		case foreignPart:
			out = append(out, p.partText())
		case typedName:
			out = append(out, p.typedWords()...)
		}
	}
	return strings.Join(out, "\n")
}

// then is t with more after it.
func (t text) then(more text) text {
	return text{format: t.format + more.format, parts: append(slices.Clone(t.parts), more.parts...)}
}

// own is text of the runner or of the command list, as it is.
func own(s string) text { return text{format: strings.ReplaceAll(s, "%", "%%")} }

// theirs is text the app, the API or a library wrote.
func theirs(s string) text { return text{format: "%s", parts: []part{foreignText(s)}} }

// whole is theirs for a whole message, which may be missing.
func whole(s string) text {
	if strings.TrimSpace(s) == "" {
		return own("an error without a message")
	}
	return theirs(s)
}

func (e *Error) Error() string { return e.Message }

// message is the error's message in parts: as the runner built it, or in
// the words of the app that made or changed it.
func (e *Error) message() text {
	if e.said.format != "" && e.said.String() == e.Message {
		return e.said
	}
	return whole(e.Message)
}

// Exit returns an error with an exit code (1 to 255; another is exit 1), a
// code and a message, for a custom command's handler. The message is the app's: the error line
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

// foreignText is text the runner did not write: errorLine replaces every
// value of the run in it.
type foreignText string

func (f foreignText) partText() string       { return string(f) }
func (f foreignText) cleaned(k known) string { return k.scrub(string(f)) }

// hostText is the address of the app's server (a host, a port with it):
// shown, unless the host is itself a value of the run.
type hostText string

func (h hostText) partText() string { return string(h) }
func (h hostText) cleaned(k known) string {
	name, port, ok := strings.Cut(string(h), ":")
	if ok && !strings.Contains(port, ":") {
		return k.token(name) + ":" + port
	}
	return k.token(string(h))
}

// valueText is a value of the run in a message of the list's: named as a
// value, never shown.
type valueText string

func (v valueText) partText() string { return string(v) }
func (v valueText) cleaned(known) string {
	if v == "" {
		return ""
	}
	return notShown
}

// foreignPart is a part that may hold a value of the run: cleaned is its
// text without one.
type foreignPart interface {
	part
	cleaned(k known) string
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

func (n codeName) partText() string       { return string(n) }
func (n codeName) cleaned(k known) string { return k.scrub(string(n)) }

// documentText names a document's operations. A name stays though the
// person typed it; a secret of the run does not.
type documentText string

func (d documentText) partText() string       { return string(d) }
func (d documentText) cleaned(k known) string { return k.hideSecrets(string(d)) }

// failure is a runner error with its code and exit.
func failure(code string, exit int, format string, parts ...part) *Error {
	return saying(code, exit, text{format: format, parts: parts})
}

// saying is an error with a message built from parts.
func saying(code string, exit int, said text) *Error {
	return &Error{Code: code, Message: said.String(), Exit: exit, said: said}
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

// foreign is the error of a failure whose text the runner did not write
// (errorText says which of it is the runner's after all).
func foreign(code string, exit int, err error) *Error { return saying(code, exit, errorText(err)) }

// notFound is a resolver's exit-5 error in the list's words (NotFound),
// each {name} one of the values it used.
func notFound(message string, uses map[string]any) *Error {
	return saying(commandspec.CodeNotFound, commandspec.ExitNotFound, filled(message, func(name string) (part, bool) {
		x, ok := uses[name]
		return valueText(textOf(x)), ok
	}))
}

// apiFailure is the error of an answer the server refused: what it wrote,
// inside the list's own message for the code when it has one ({message}
// stands for the server's text), with the error's path and request id.
func apiFailure(errs commandspec.Errors, code string, exit, status int, first GraphQLError, requestID string) *Error {
	said := whole(first.Message)
	if strings.TrimSpace(first.Message) == "" {
		if said = own("the server gave ").then(said); status >= http.StatusMultipleChoices {
			said = text{format: "the server answered HTTP %s", parts: []part{figure(status)}}
		}
	}
	e := saying(code, exit, listed(errs, code, said))
	e.Path, e.RequestID = first.Path, requestID
	return e
}

// listed is said inside the list's message for the code, if it has one.
func listed(e commandspec.Errors, code string, said text) text {
	message, ok := e.Messages[code]
	if !ok {
		return said
	}
	out := text{}
	for i, piece := range strings.Split(message, messagePlaceholder) {
		if i > 0 {
			out = out.then(said)
		}
		out = out.then(own(piece))
	}
	return out
}

// messagePlaceholder stands for the server's text in Errors.Messages.
const messagePlaceholder = "{message}"

// filled is a message of the list with its {name} placeholders as parts;
// one that part does not know stays as it is written.
func filled(message string, value func(name string) (part, bool)) text {
	out, at := text{}, 0
	for _, m := range commandspec.Placeholder.FindAllStringIndex(message, -1) {
		v, ok := value(message[m[0]+1 : m[1]-1])
		if !ok {
			continue
		}
		out = out.then(own(message[at:m[0]])).then(text{format: "%s", parts: []part{v}})
		at = m[1]
	}
	return out.then(own(message[at:]))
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
	if err = appError(err); err == nil {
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

// exitFits reports whether a program may exit with code. A system keeps the
// low 8 bits of any other, so 256 would read as success; Windows keeps 32.
func exitFits(code int) bool {
	return code >= 0 && (code <= math.MaxUint8 || runtime.GOOS == "windows")
}

// errorLine is the exit point: a code that does not fit, or 0 with an error
// to report, is exit 1, and the line says so. It turns a run's error into the error line
// (nil for a silent child exit) and the exit code. A message the runner
// built is built again from its parts, each foreign one cleaned and each
// typed name named back only when known.mayEcho allows it; any other (an
// *Error the app made or changed, any other error) is foreign text.
func (inv *invocation) errorLine(err error) (*Error, int) {
	if err = appError(err); err == nil {
		// Unreached: every place that takes an error of the app's asks
		// appError itself. A run that failed never reads as done.
		err = internal("the run failed with a nil error of the app's")
	}
	var ce *exitError
	if errors.As(err, &ce) {
		if exitFits(ce.code) {
			return nil, ce.code
		}
		err = internal("the app gave the exit code %s, outside 0 to 255", figure(ce.code))
	}
	var e *Error
	if !errors.As(err, &e) {
		e = foreign(commandspec.CodeAPIError, commandspec.ExitAPIError, err)
	}
	line := *e
	said := line.message()
	if line.Code != commandspec.CodeInterrupted || line.Exit != commandspec.ExitInterrupted {
		said = said.then(inv.did.words()) // interrupted says it itself
	}
	switch {
	case line.Exit == commandspec.ExitOK:
		// An *Error whose Exit was left out, most often.
		said = said.then(own(" (the app gave this error the exit code 0, which is success)"))
		line.Exit = commandspec.ExitAPIError
	case !exitFits(line.Exit):
		said = said.then(text{format: " (the app gave the exit code %s, outside 0 to 255)", parts: []part{figure(line.Exit)}})
		line.Exit = commandspec.ExitAPIError
	}
	text := said.notOwn() + "\n" + line.RequestID
	if !inv.codeNames()[line.Code] {
		text += "\n" + line.Code
	}
	for _, p := range line.Path {
		text += "\n" + pathText(p)
	}
	ctx := inv.ctx
	if ctx == nil || ctx.Err() != nil {
		ctx = context.Background() // the line of a run Ctrl-C ended is written
	}
	if unlessStopped(ctx, func(work *effort) {
		k := inv.seen.known(text, inv.secretAnswerKeys(), inv.formatNames(), work)
		line.Message = k.say(said)
		line.Code = k.code(line.Code, inv.codeNames())
		line.Path = k.path(line.Path, inv.pathNames())
		line.RequestID = k.token(line.RequestID)
	}) {
		return inv.errorLine(inv.interrupted())
	}
	return &line, line.Exit
}

// codeNames are the error codes that are names: the runner's own and those
// the list maps or gives an exit.
func (inv *invocation) codeNames() map[string]bool {
	names := map[string]bool{}
	for _, c := range runnerCodes {
		names[c] = true
	}
	for _, c := range commandspec.ExitNames {
		names[c] = true
	}
	if inv.list == nil {
		return names
	}
	for c := range inv.list.Errors.Exact {
		names[c] = true
	}
	for _, c := range inv.list.Errors.Exits {
		names[c] = true
	}
	return names
}

// runnerCodes are the runner's codes beside the exit names.
var runnerCodes = []string{commandspec.CodeHook, commandspec.CodeInternal, commandspec.CodePagingLoop, commandspec.CodePagingCut, commandspec.CodePagingCapped}

// pathNames are the names an error's path may hold: the fields, aliases
// and arguments of the documents sent, and the fields of the list's input
// objects.
func (inv *invocation) pathNames() map[string]bool {
	names := map[string]bool{}
	for _, doc := range inv.seen.docs.all() {
		docNames(doc, names)
	}
	if inv.list == nil {
		return names
	}
	for _, t := range inv.list.Inputs {
		for _, f := range t.Fields {
			names[f.Name] = true
		}
	}
	return names
}

// writeErrorLine writes the error line: a short human line first when
// stderr is a terminal, then always one JSON line.
func (a *App) writeErrorLine(e *Error, human bool) {
	a.toStderr(func(w io.Writer) {
		if human {
			_, _ = fmt.Fprintf(w, "%s: %s\n", a.root.Name(), output.Printable(e.Message))
		}
		_ = output.WriteShownJSON(w, e)
	})
}

// toStderr writes on the app's stderr, one goroutine at a time and never
// during a write on stdout: the app may give one writer for both. A writer
// of the app's that panics is one that fails: nothing is left to say it on.
func (a *App) toStderr(write func(w io.Writer)) {
	defer func() { _ = recover() }()
	a.pipe.between(func() { write(a.errOut) })
}

// note writes a note of the runner (not an error) on stderr, built as a
// runner message is.
func (inv *invocation) note(format string, parts ...part) {
	inv.app.toStderr(func(w io.Writer) { _, _ = fmt.Fprintln(w, compose(format, parts)) })
}

// completionFailed answers a completion request whose words are refused,
// as cobra does (no words, the shell's default completion, the reason on
// stderr, exit 0), with the reason in the runner's words: cobra's quotes
// the whole line, and a secret typed on it.
func (inv *invocation) completionFailed(cmd *cobra.Command, err error) {
	inv.seen.ran(cmd)
	e, _ := inv.errorLine(err)
	_, _ = fmt.Fprintf(inv.app.out, ":%d\n", cobra.ShellCompDirectiveDefault)
	inv.app.toStderr(func(w io.Writer) { _, _ = fmt.Fprintf(w, "[Debug] [Error] %s\n", output.Printable(e.Message)) })
}

// panicked is the error of a run the app's code panicked in: an app bug,
// code internal, exit 1; the panic's value is not shown.
func panicked() *Error {
	return internal("the app's code panicked (a bug in the app; the panic's value and stack are not shown)")
}

// errCtrlC is Ctrl-C read as a key: the terminal, raw, sent no signal.
var errCtrlC = errors.New("interrupted")

// errTooLong is a read that met its limit (tooLong says it to a person).
var errTooLong = errors.New("too long")

// underPrefix is err under a code and exit of the runner's, with the
// runner's prefix before its message.
func underPrefix(code string, exit int, prefix specText, err error) *Error {
	var said text
	if e := (*Error)(nil); errors.As(err, &e) {
		said = e.message()
	} else {
		said = errorText(err)
	}
	return saying(code, exit, own(string(prefix)).then(said))
}

// then is e with more of the runner's words after its message.
func (e *Error) then(format string, parts ...part) *Error {
	return saying(e.Code, e.Exit, e.said.then(text{format: format, parts: parts}))
}

// notWholeEither is the error of an answer that is not whole (partial) and
// that could not be printed: why not, then what the partial error says,
// with its path and request id.
func notWholeEither(err error, partial *Error) *Error {
	e := underPrefix(commandspec.CodeOutputFailed, commandspec.ExitOutputFailed, "", err)
	e.said = e.said.then(own("; the answer is not whole either: ")).then(underPrefix(partial.Code, partial.Exit, "", partial).said)
	e.Message, e.Path, e.RequestID = e.said.String(), partial.Path, partial.RequestID
	return e
}

// waitsForItself is the error of a wait that leads back to itself: a value
// that needs itself, or a print inside a print. circle is what was asked on
// the way, the first of it again at the end.
func waitsForItself(circle []waitKey) *Error {
	if circle[0].kind == waitPrint {
		return internal("a Go format or a column's Func called c.Print while c.Print was calling it; write to the writer the format gets")
	}
	var names []string
	for _, k := range circle {
		name := k.name
		switch k.kind {
		case waitResolver:
			name = commandspec.ResolveCommand + name
		case waitDocument, waitPrint:
			continue // on the way, but no name of the list's
		}
		if len(names) == 0 || names[len(names)-1] != name || k == circle[len(circle)-1] {
			names = append(names, name)
		}
	}
	return internal("the lookup of a value needs itself: %s", joined(names, " > "))
}

// confirmRefused is an exit-10 error: a confirmation was not given.
func confirmRefused(format string, parts ...part) *Error {
	return failure(commandspec.CodeConfirmationRequired, commandspec.ExitConfirmationRequired, format, parts...)
}
