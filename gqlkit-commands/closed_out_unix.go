//go:build !windows

package commands

import (
	"os"
	"os/signal"
	"syscall"
)

// pipeClosedErrno: on Unix a closed pipe is EPIPE, which readerGone
// checks first.
func pipeClosedErrno(syscall.Errno) bool { return false }

// catchSigpipe turns the SIGPIPE a write to a closed stdout raises into
// an EPIPE error for the length of a run: without it Go ends the
// program with the signal (exit 141 in a shell) before the runner sees
// the write fail. stop gives the signal back.
func catchSigpipe() (stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGPIPE)
	return func() { signal.Stop(ch) }
}
