package commands

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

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
}

func (e *Error) Error() string { return e.Message }

// Exit returns an error with an exit code, a code and a message, for a
// custom command's handler.
func Exit(code int, errCode, msg string) error {
	return &Error{Code: errCode, Message: msg, Exit: code}
}

// usage is an exit-2 error.
func usage(format string, args ...any) *Error {
	return &Error{Code: commandspec.CodeUsage, Message: fmt.Sprintf(format, args...), Exit: commandspec.ExitUsage}
}

// internal is a mistake in the app's Go code, not in what the person typed:
// a command, value or variable name the list does not have.
func internal(format string, args ...any) *Error {
	return &Error{Code: commandspec.CodeInternal, Message: errPrefix + fmt.Sprintf(format, args...), Exit: commandspec.ExitAPIError}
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

// toError turns any error into an *Error (or the silent child exit).
func toError(err error) (*Error, int) {
	var ce *exitError
	if errors.As(err, &ce) {
		return nil, ce.code
	}
	var e *Error
	if errors.As(err, &e) {
		return e, e.Exit
	}
	return &Error{Code: commandspec.CodeAPIError, Message: err.Error(), Exit: commandspec.ExitAPIError}, commandspec.ExitAPIError
}

// writeError writes the error: a short human line first when stderr is a
// terminal, then always one JSON line.
func writeError(w io.Writer, appName string, e *Error, human bool) {
	if human {
		_, _ = fmt.Fprintf(w, "%s: %s\n", appName, output.Printable(e.Message))
	}
	_ = output.WriteJSONLine(w, e)
}
