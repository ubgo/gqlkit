package commands

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What an error says of the changes its run sent (changes.go).

// words are what the error of a failed run says of its changes.
func (d *runFlags) words() text {
	switch d.change() {
	case changeSent:
		return own(" (the change was sent and may have run)")
	case changeRan:
		return own(" (the change had run)")
	case changeEarlier:
		return own(" (an earlier change had run)")
	}
	return text{}
}

// interrupted is the error of a run Ctrl-C ended (exit 130). It never
// reads as if nothing happened when a change ran or may have.
func (inv *invocation) interrupted() *Error {
	switch inv.did.change() {
	case changeSent:
		return failure(commandspec.CodeInterrupted, commandspec.ExitInterrupted, "interrupted; the change was sent and may have run")
	case changeRan, changeEarlier:
		return failure(commandspec.CodeInterrupted, commandspec.ExitInterrupted, "interrupted after the change had run")
	}
	return failure(commandspec.CodeInterrupted, commandspec.ExitInterrupted, "interrupted")
}

// hookFailedToo is the error of an after hook that failed on an answer the
// API refused (refused; nil: it did not): the API's, its code, exit and
// path kept, with the hook's words after it. An *Error the hook chose for
// the API's failure stays the hook's.
func hookFailedToo(refused *Error, err error) error {
	var e *Error
	if refused == nil || errors.As(err, &e) && e.Code != commandspec.CodeHook {
		return err
	}
	both := *refused
	both.said = refused.said.then(own("; an after hook failed too: ")).then(underPrefix(e.Code, e.Exit, "", err).said)
	both.Message = both.said.String()
	return &both
}
