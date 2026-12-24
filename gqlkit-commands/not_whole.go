package commands

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// An answer that is not whole (data and errors, a cut list) comes back to the
// app's Go code as a Result with no error, so that the code can use the data.
// Code that forgets to ask Result.Partial would lose the error, and a count of
// a cut list or a change that failed would read as done. So the run keeps each
// one, and one the code did not deal with ends the run as it ends a generated
// command.

// notWhole is one such answer: its exit-11 error, and whether the app's code
// was given it (it printed the Result or asked Partial).
type notWhole struct {
	err   *Error
	given atomic.Bool
}

// give is the error, which from here on is the code's to decide about.
func (n *notWhole) give() error {
	n.given.Store(true)
	return n.err
}

// notWholes are those of a run, in the order the answers came.
type notWholes struct {
	mu  sync.Mutex
	all []*notWhole
}

// hand gives the app's Go code a Result: every one that leaves the runner
// (Ctx.Call, Ctx.CallAll, a wrapper's next) goes through it.
func (inv *invocation) hand(r *Result, err error) (*Result, error) {
	if err != nil || r == nil || r.partial == nil {
		return r, err
	}
	r.held = &notWhole{err: r.partial}
	inv.notWhole.mu.Lock()
	defer inv.notWhole.mu.Unlock()
	inv.notWhole.all = append(inv.notWhole.all, r.held)
	return r, nil
}

// codeEnded is what a run ends with whose Go code returned err: an error of
// its own as it is, else the first answer that was not whole and that the code
// did not deal with. Output that could not be printed (exit 12) names that one
// too: what the answer lacks may be why.
func (inv *invocation) codeEnded(err error) error {
	var silent *exitError
	var e *Error
	unprinted := errors.As(err, &e) && e.Code == commandspec.CodeOutputFailed
	if err != nil && !unprinted && (!errors.As(err, &silent) || silent.code != commandspec.ExitOK) {
		return err
	}
	inv.notWhole.mu.Lock()
	defer inv.notWhole.mu.Unlock()
	for _, n := range inv.notWhole.all {
		switch {
		case n.given.Load():
		case unprinted:
			return notWholeEither(err, n.err)
		default:
			return n.err
		}
	}
	return err
}
