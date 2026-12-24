package commands

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What an error says of what its run sent: the lookup it is of, and the
// changes (changes.go).

// words are what the error of a failed run says of its requests; lookup is
// the lookup that failed, "" when something else did.
func (d *runFlags) words(lookup specText) text {
	if lookup == "" {
		return d.changeWords()
	}
	said := text{format: " (the lookup of %s failed", parts: []part{lookup}}
	switch {
	case !d.sent.Load():
		said = said.then(own("; nothing was sent"))
	case !d.asked.Load():
		said = said.then(own("; only lookups were sent"))
	}
	return said.then(own(")")).then(d.changeWords())
}

// changeWords are words of the changes.
func (d *runFlags) changeWords() text {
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

// notWholeEither is the error of an answer that is not whole (partial) and
// that could not be printed: why not, then what the partial error says,
// with its path and request id.
func notWholeEither(err error, partial *Error) *Error {
	e := underPrefix(commandspec.CodeOutputFailed, commandspec.ExitOutputFailed, "", err)
	e.said = e.said.then(own("; the answer is not whole either: ")).then(underPrefix(partial.Code, partial.Exit, "", partial).said)
	e.Message, e.Path, e.RequestID = e.said.String(), partial.Path, partial.RequestID
	return e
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

// verdict is the error an after hook chose for an answer (Exit): what the app
// found in it, such as a change the API refused in userErrors. A change it is
// about did not run (runFlags.disowned), and its message may quote the answer,
// as a GraphQL error's does: only secrets and what a person gave are hidden.
type verdict struct{ err error }

func (v *verdict) Error() string { return v.err.Error() }

func (v *verdict) Unwrap() error { return v.err }

// verdictOf is the error of an after hook, a verdict where the app made it.
func verdictOf(err error) error {
	var e *Error
	if errors.As(err, &e) && e.said.format == "" {
		return &verdict{err}
	}
	return err
}
