//go:build windows

package commands

import "syscall"

// Windows error numbers of a write to a pipe whose reader left.
const (
	errorBrokenPipe syscall.Errno = 109 // ERROR_BROKEN_PIPE
	errorNoData     syscall.Errno = 232 // ERROR_NO_DATA: the pipe is being closed
)

// pipeClosedErrno reports a Windows pipe whose reader left.
func pipeClosedErrno(no syscall.Errno) bool { return no == errorBrokenPipe || no == errorNoData }

// catchSigpipe does nothing on Windows: it has no SIGPIPE, a write to a
// closed pipe fails with an error.
func catchSigpipe() (stop func()) { return func() {} }
