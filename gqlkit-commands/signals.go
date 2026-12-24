package commands

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// End ends the program with the exit code of Execute. After Ctrl-C it ends by
// the signal itself, which is what a shell looks at: bash goes on with the next
// round of a loop when a program only exits with 130. On Windows, and where the
// program was started with the interrupt ignored, it is os.Exit.
//
//	func main() { commands.End(newApp().Execute(os.Args[1:])) }
func End(code int) {
	if code == ExitInterrupted && !signal.Ignored(os.Interrupt) {
		raiseInterrupt()
	}
	os.Exit(code)
}

// endings are the signals that end a run: Ctrl-C, a timeout, a closed terminal.
var endings = []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}

// interruptible is the context of a run, ended by the first of endings, with the
// error of the run as its cause. A second one kills the program, should the
// app's code not stop. One the program was started to ignore stays ignored: a
// shell starts a background job of a script so, and nohup a program. While
// program is true a Ctrl-C is that program's alone, which the terminal sent it.
func interruptible(program func() bool) (ctx context.Context, done func()) {
	ctx, cancel := context.WithCancelCause(context.Background())
	came := make(chan os.Signal, 1)
	for _, s := range endings {
		if !signal.Ignored(s) {
			signal.Notify(came, s)
		}
	}
	go func() {
		for {
			select {
			case s := <-came:
				if s == os.Interrupt && program() {
					continue
				}
				signal.Stop(came)
				by, _ := s.(syscall.Signal)
				cancel(interrupted(by))
			case <-ctx.Done():
			}
			return
		}
	}()
	return ctx, func() { signal.Stop(came); cancel(nil) }
}

// interrupted is the error of a run a signal ended, with the exit code a shell
// gives such a program.
func interrupted(by syscall.Signal) error {
	return &Error{Code: CodeInterrupted, Message: "interrupted", Exit: 128 + int(by)}
}
