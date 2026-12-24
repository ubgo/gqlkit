package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Error is a failure with its exit code: one JSON line on stderr. The line
// never shows a secret of the run.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Exit    int    `json:"exit"`
	// Path is the GraphQL error's path, a list of names and list indexes.
	Path      json.RawMessage `json:"path,omitempty"`
	RequestID string          `json:"requestId,omitempty"`
	// own is the app's own sentence about the run (Exit).
	own bool
	// status is the exit code of a partial answer had it no data.
	status int
}

func (e *Error) Error() string {
	if e == nil {
		return "" // an app's `var e *Error; return e`, which is no error
	}
	return e.Message
}

// Exit is an error that ends the program with an exit code: one every app has
// (ExitNotFound with CodeNotFound) or one of the app's own, 64 to 113. The
// message stands as it is: after a change that ran, say so in it where it
// matters.
func Exit(code int, errCode, message string) error {
	return &Error{Code: errCode, Message: message, Exit: code, own: true}
}

// silent ends the program with an exit code and no error line.
type silent int

func (s silent) Error() string { return fmt.Sprintf("exit %d", int(s)) }

// SilentExit ends the program with an exit code and prints nothing.
func SilentExit(code int) error {
	if code == ExitOK {
		return nil
	}
	return silent(code)
}

// PassExit passes the exit code of a program the app ran (*exec.ExitError) on
// silently, as a shell gives it: 128 and the number of the signal that killed
// it. Any other error is returned as it is.
func PassExit(err error) error {
	var child *exec.ExitError
	if !errors.As(err, &child) {
		return err
	}
	if ws, ok := child.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return silent(128 + int(ws.Signal()))
	}
	return silent(child.ExitCode())
}

// Missing is the exit-2 error for something the person must give: "--name".
func Missing(what string) error { return usage("missing %s", what) }

func usage(format string, args ...any) error {
	return &Error{Code: CodeUsage, Message: fmt.Sprintf(format, args...), Exit: ExitUsage}
}

// internal is a mistake of the program itself.
func internal(format string, args ...any) error {
	return &Error{Code: CodeInternal, Message: fmt.Sprintf(format, args...), Exit: ExitAPIError}
}

// panicked is a bug in the app's Go. What it panicked with is shown only where
// Go made it: a text of the app's may hold a secret.
func panicked(p any) error {
	if fault, ok := p.(runtime.Error); ok {
		return internal("the program failed: %v", fault)
	}
	return internal("the program failed: its Go code panicked, with a value that is not shown since it may hold a secret")
}

// nilPointer is whether err is a nil pointer of some error type, which an app
// that returns its own type makes of "no error".
func nilPointer(err error) bool {
	v := reflect.ValueOf(err)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// finish is the one way out of a run: it gives the exit code of err and writes
// its line. Nothing else in this package writes an error.
func (r *run) finish(err error) int {
	if r.out.closed.Load() || r.app.program.Load() && err != nil && readerGone(err) {
		return ExitOK // the reader of stdout has what it wanted (| head)
	}
	if failed := r.out.failed.Load(); failed != nil && r.ctx.Err() == nil {
		text := "the output could not be written: " + (*failed).Error()
		if r.dry {
			text += "; no request was sent"
		}
		err = &Error{Code: CodeOutputFailed, Message: text, Exit: ExitOutputFailed}
	}
	e := r.asError(err)
	if e == nil {
		return ExitOK
	}
	if holes := r.holes.Load(); holes != nil && e.Code == CodeOutputFailed {
		whole := *e
		whole.Message += "; and the answer was not whole: " + holes.Message
		e = &whole
	}
	var quiet silent
	// Ctrl-C went to the program the command ran, too, and its exit code says
	// what that made of it.
	if errors.As(err, &quiet) && (r.ctx.Err() == nil || r.app.program.Load() && e.Exit == ExitInterrupted) {
		return exitCode(int(quiet))
	}
	line := *e
	line.Message = r.secrets.hide(cmpText(e.Message, "an error without a message"))
	if line.Exit = exitCode(e.Exit); line.Exit != e.Exit && e.Exit != ExitOK {
		line.Message += fmt.Sprintf(" (exit code %d is none a program can have)", e.Exit)
	}
	if !e.own {
		line.Message += r.changeNote()
	}
	line.RequestID = r.secrets.hide(e.RequestID)
	line.Path = nil
	if path, err := output.Decode(e.Path); err == nil && path != nil {
		line.Path, _ = output.Marshal(r.secrets.hideIn(path))
	}
	if _, known := codes[e.Code]; !known {
		line.Code = r.secrets.hide(cmpText(e.Code, CodeAPIError))
	}
	r.writeLine(line)
	return line.Exit
}

func (r *run) writeLine(line Error) {
	b, err := output.Marshal(line)
	if err != nil {
		b = []byte(`{"code":"internal","message":"the error cannot be written","exit":1}`)
	}
	text := output.EscapeControls(string(b)) + "\n"
	if r.app.terminal().Err {
		text = r.app.set.Name + ": " + output.OneLine(line.Message) + "\n" + text
	}
	_, _ = r.app.opts.Stderr.Write([]byte(text))
}

// codes are the error codes this package gives, which no secret changes.
var codes = func() map[string]bool {
	known := map[string]bool{CodeInternal: true, CodePagingLoop: true, CodePagingCut: true, CodePagingCapped: true}
	for _, name := range commandspec.ExitNames {
		known[name] = true
	}
	return known
}()

func cmpText(text, otherwise string) string {
	if strings.TrimSpace(text) == "" {
		return otherwise
	}
	return text
}

// exitCode is a code a shell can give; 0 would call a failure a success.
func exitCode(code int) int {
	const most = 255
	if code <= ExitOK || code > most {
		return ExitAPIError
	}
	return code
}

// asError is err as an Error; nil when there is none.
func (r *run) asError(err error) *Error {
	var e *Error
	switch {
	case err == nil:
		return nil
	case r.ctx.Err() != nil:
		errors.As(context.Cause(r.ctx), &e)
		return e
	case errors.As(err, &e):
		return e // a nil *Error of the app is no error
	case commandLine(err), errors.Is(err, ErrNotSet):
		return &Error{Code: CodeUsage, Message: err.Error(), Exit: ExitUsage}
	}
	return &Error{Code: CodeAPIError, Message: err.Error(), Exit: ExitAPIError}
}

// commandLine is whether err is cobra's about the command line. It has no type
// for these.
func commandLine(err error) bool {
	return slices.ContainsFunc([]string{"unknown command ", "required flag(s) ", "if any flags in the group ", "at least one of the flags in the group "},
		func(start string) bool { return strings.HasPrefix(err.Error(), start) })
}

// changeNote says what became of a change the run sent before it failed, since
// running it again may do it twice.
func (r *run) changeNote() string { return changeNotes[r.change.Load()] }

var changeNotes = map[int32]string{
	lookedUp:   " (only lookups were sent)",
	changeSent: " (the change was sent and may have run)",
	changeRan:  " (the change had run)",
}

// What is known of the last mutation of a run. lookedUp says that
// lookups were sent and nothing else, asked that another request was.
const (
	changeNone int32 = iota
	lookedUp
	asked
	changeSent
	changeRan
)

// flagError is pflag's error for a flag as exit 2, without the value it may
// quote.
func flagError(_ *cobra.Command, err error) error {
	text := err.Error()
	if m := badValue.FindStringSubmatch(text); m != nil {
		return usage("the value of %s does not fit it", m[1])
	}
	if strings.HasPrefix(text, "bad flag syntax") {
		return usage("a flag without a name")
	}
	text, _, _ = strings.Cut(text, " in -") // a value may stand in a cluster of short flags
	if flag, ok := strings.CutPrefix(text, "unknown flag: "); ok {
		flag, _, _ = strings.Cut(flag, " ") // "--pin 1234" quoted as one word
		text = "unknown flag: " + flag
	}
	return usage("%s", text)
}

// badValue is pflag's error for a value; the flag is "-n, --name" in it.
var badValue = regexp.MustCompile(`(?s)^invalid argument .* for "([^"]*)" flag: `)

// GraphQLError is one error of an answer.
type GraphQLError struct {
	Message string
	// Code is the server's code of the error, extensions.code.
	Code string
	// Path is a list of field names and list indexes.
	Path json.RawMessage
	// Extensions is the whole object the server sent.
	Extensions json.RawMessage
}

// UnmarshalJSON reads the error as a server sends it.
func (e *GraphQLError) UnmarshalJSON(b []byte) error {
	var sent struct {
		Message    string          `json:"message"`
		Path       json.RawMessage `json:"path"`
		Extensions json.RawMessage `json:"extensions"`
	}
	if err := json.Unmarshal(b, &sent); err != nil {
		return err
	}
	var extensions struct {
		Code codeText `json:"code"`
	}
	_ = json.Unmarshal(sent.Extensions, &extensions) // no object: no code
	*e = GraphQLError{Message: sent.Message, Code: string(extensions.Code), Path: sent.Path, Extensions: sent.Extensions}
	return nil
}

// codeText is a code that may be a text or a number; anything else is none.
type codeText string

// UnmarshalJSON reads it.
func (t *codeText) UnmarshalJSON(b []byte) error {
	switch v, _ := output.Decode(b); v.(type) {
	case string, json.Number:
		*t = codeText(output.Text(v))
	}
	return nil
}
