//go:build windows

package commands

// raiseInterrupt does nothing on Windows: a program there ends with an
// exit code only.
func raiseInterrupt() {}

// interruptGroup does nothing on Windows: it has no process groups to
// signal.
func interruptGroup() {}
