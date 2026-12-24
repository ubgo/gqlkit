//go:build !windows

package commands

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// raiseWait is how long raiseInterrupt waits for the signal to end the
// program; it returns when something else keeps it alive.
const raiseWait = time.Second

// raiseInterrupt ends the program by SIGINT, with its default action.
func raiseInterrupt() {
	signal.Reset(os.Interrupt)
	if syscall.Kill(syscall.Getpid(), syscall.SIGINT) == nil {
		time.Sleep(raiseWait)
	}
}

// interruptGroup sends the SIGINT a raw terminal did not: to the whole
// process group, so a script the program runs in ends with it.
func interruptGroup() { _ = syscall.Kill(0, syscall.SIGINT) }

// catchSigpipe turns the SIGPIPE a write to a closed stdout raises into
// an EPIPE error for the length of a run: without it Go ends the
// program with the signal (exit 141 in a shell) before the runner sees
// the write fail. stop gives the signal back.
func catchSigpipe() (stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGPIPE)
	return func() { signal.Stop(ch) }
}

// pipeClosed: here a closed pipe is EPIPE, which readerGone knows.
func pipeClosed(syscall.Errno) bool { return false }
