package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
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
//     userWord (a word a person typed, named back only when it looks like a
//     command name: lower-case letters, digits and hyphens, up to 32 long).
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
//     saw (seen): each argv word and its pieces, what stdin, a file or a
//     prompt gave, and every value of the answers the run got or printed,
//     unless it looks like a command name. Its code is kept as given.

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
	// failure): nothing in it is a value, so errorLine leaves it whole.
	own bool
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

// userWord is a word a person typed where a command (or flag, or format)
// name goes. It is named back, quoted after a space, only when it looks
// like a command name; any other word gives "", so it never shows.
type userWord string

func (w userWord) partText() string {
	if !commandWordShape.MatchString(string(w)) {
		return ""
	}
	return fmt.Sprintf(" %q", string(w))
}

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
	return &Error{Code: code, Message: compose(format, parts), Exit: exit, own: own}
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

// seen is every value a run took in or got back, which no error line may
// repeat: the argv words, what stdin, a file or a prompt gave, and the
// answers (sent back or printed). The answers are walked only when an
// error needs it.
type seen struct {
	words   []string
	texts   []string
	answers []any
}

// minPiece is the shortest piece of a word or a text that is replaced on
// its own: shorter ones ("a", "x") are replaced only as a whole word.
const minPiece = 3

// pieceSplit splits a word or a text into the pieces a message may quote
// alone: a flag's value after =, the words of a quoted phrase, the items
// of a list, the strings of a JSON text.
var pieceSplit = regexp.MustCompile(`[\s=,;:"'{}\[\]()<>/@?&#]+`)

// values are the texts to replace, longest first, so a value that holds
// another is replaced whole.
func (s *seen) values() []string {
	set := map[string]bool{}
	add := func(v string, whole bool) {
		v = strings.TrimLeft(v, "-")
		if v == "" || commandWordShape.MatchString(v) || !whole && len(v) < minPiece {
			return
		}
		set[v] = true
	}
	for _, w := range s.words {
		add(w, true)
		if strings.HasPrefix(w, "-") {
			if _, v, ok := strings.Cut(w, "="); ok {
				add(v, true) // --flag=VALUE: the value is a whole word
			}
		}
		for _, p := range pieceSplit.Split(w, -1) {
			add(p, false)
		}
	}
	for _, t := range s.texts {
		add(strings.TrimSpace(t), true)
		for _, p := range pieceSplit.Split(t, -1) {
			add(p, false)
		}
	}
	for _, a := range s.answers {
		raw, ok := a.(json.RawMessage)
		if !ok {
			raw, _ = json.Marshal(a) // a Go value a handler printed
		}
		v, err := decodeJSON(raw)
		if err != nil {
			continue
		}
		walkLeaves(v, func(v string) {
			add(v, false)
			for _, p := range pieceSplit.Split(v, -1) {
				add(p, false)
			}
		})
	}
	// A value with a control character shows escaped in a message that
	// quotes JSON or Go text ("a\u001b[31m"): its escaped forms and their
	// pieces are replaced too, so no part of it stays.
	for _, v := range slices.Collect(maps.Keys(set)) {
		for _, e := range escapedForms(v) {
			add(e, true)
			for _, p := range pieceSplit.Split(e, -1) {
				add(p, false)
			}
		}
	}
	out := slices.Collect(maps.Keys(set))
	// Longest first; equal lengths in order, so the result is stable.
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	return out
}

// escapedForms are v as JSON and as a Go quoted string write it (without
// the quotes), where that differs from v: a value with a control or
// non-printing character.
func escapedForms(v string) []string {
	var out []string
	if b, err := json.Marshal(v); err == nil {
		if e := string(b[1 : len(b)-1]); e != v {
			out = append(out, e)
		}
	}
	if q := strconv.Quote(v); q[1:len(q)-1] != v {
		out = append(out, q[1:len(q)-1])
	}
	return out
}

// walkLeaves calls fn with the text of every string and number in v.
func walkLeaves(v any, fn func(string)) {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			walkLeaves(e, fn)
		}
	case []any:
		for _, e := range x {
			walkLeaves(e, fn)
		}
	case string:
		fn(x)
	case json.Number:
		fn(x.String())
	case float64:
		fn(strconv.FormatFloat(x, 'f', -1, 64))
	case int64:
		fn(strconv.FormatInt(x, 10))
	case int:
		fn(strconv.Itoa(x))
	}
}

// notShown stands for a value an error line leaves out.
const notShown = "(not shown)"

// scrub replaces each of values in msg where it stands as a word of its
// own: a value inside a longer run of letters and digits is left, so a
// short value never cuts a word of the message.
func scrub(msg string, values []string) string {
	for _, v := range values {
		var b strings.Builder
		i := 0
		for {
			j := strings.Index(msg[i:], v)
			if j < 0 {
				b.WriteString(msg[i:])
				break
			}
			j += i
			end := j + len(v)
			if wordByte(msg, j-1) && wordByte(msg, j) || wordByte(msg, end-1) && wordByte(msg, end) {
				b.WriteString(msg[i:end]) // inside a longer word
			} else {
				b.WriteString(msg[i:j])
				b.WriteString(notShown)
			}
			i = end
		}
		msg = b.String()
	}
	return msg
}

// wordByte reports whether s[i] is a letter, a digit, an underscore or
// part of a non-ASCII letter; out of range is not.
func wordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// errorLine is the exit point: it turns a run's error into the error line
// (nil for a silent child exit) and the exit code. A message the runner
// built from parts stays as it is; any other is scrubbed of the run's
// values; an error that is no *Error says what the app said, scrubbed
// too, and a jq failure inside it is said in jqReason's words.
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
	if !line.own {
		line.Message = scrub(line.Message, inv.seen.values())
	}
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
		return &Error{Code: code, Exit: exit, Message: string(prefix) + e.Message, own: e.own}
	}
	return foreign(code, exit, string(prefix)+libraryText(err))
}

// confirmRefused is an exit-10 error: a confirmation was not given.
func confirmRefused(format string, parts ...part) *Error {
	return failure(commandspec.CodeConfirmationRequired, commandspec.ExitConfirmationRequired, format, parts...)
}
