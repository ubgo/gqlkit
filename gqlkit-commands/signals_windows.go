//go:build windows

package commands

import "syscall"

// raiseInterrupt does nothing on Windows: a program there ends with an
// exit code only.
func raiseInterrupt() {}

// interruptGroup does nothing on Windows: it has no process groups to
// signal.
func interruptGroup() {}

// whenKilled does nothing on Windows: no signal ends a program there.
func whenKilled(func()) (stop func()) { return func() {} }

// catchSigpipe does nothing on Windows: a write to a closed pipe is an error.
func catchSigpipe() (stop func()) { return func() {} }

// pipeClosed are Windows' errors of a write to a pipe whose reader left:
// ERROR_BROKEN_PIPE and ERROR_NO_DATA.
func pipeClosed(no syscall.Errno) bool { return no == 109 || no == 232 }
