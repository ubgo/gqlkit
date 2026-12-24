package commands

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// sendLookup sends a request that finds a value or an argument (name) for the
// command: a fallback, a list lookup, a Query of Options.Value. Its error
// ends the run before the command's own request, so it says so
// (runFlags.words). An answer with data and an error is a failure too, though
// the data may hold what is looked for: a change must not act on an id the
// server does not vouch for, and exit 11 would tell the caller that data was
// printed or a change ran.
func (inv *invocation) sendLookup(name string, cl *call) (*answer, error) {
	cl.lookup = specText(name)
	ans, err := inv.send(cl)
	if err == nil {
		return ans, nil
	}
	err = withoutData(err)
	var e *Error
	if !errors.As(err, &e) {
		return nil, err
	}
	of := *e
	of.lookup = cl.lookup
	return nil, insteadOf(e, &of, err)
}

// withoutData is a request's error for one who gets no data with it: exit 11
// says that there is some, so a partial answer's error is the failure its
// code stands for.
func withoutData(err error) error {
	var e *Error
	if !errors.As(err, &e) || e.Exit != commandspec.ExitPartial {
		return err
	}
	of := *e
	if e.unread != nil {
		of = *e.unread
	}
	if of.Exit == commandspec.ExitPartial { // by a Sender's or the list's choice
		of.Exit = commandspec.ExitAPIError
		if of.Code == commandspec.CodePartial {
			of.Code = commandspec.CodeAPIError
		}
	}
	return insteadOf(e, &of, err)
}

// insteadOf is err with of in place of its *Error e. The app may look for
// what it wrapped around e, so that stays in the chain.
func insteadOf(e, of *Error, err error) error {
	if err == error(e) { //nolint:errorlint // e itself, not one that wraps it
		return of
	}
	return &soundError{text: err.Error(), inner: []error{of, err}}
}
