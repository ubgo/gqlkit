package commands

import (
	"context"
	"os"
	"os/signal"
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

// interruptible is the context of a run, ended by the first Ctrl-C. A second
// one kills the program, should the app's code not stop. An interrupt the
// program was started to ignore stays ignored: a shell starts a background job
// of a script so.
func interruptible() (ctx context.Context, done func()) {
	if signal.Ignored(os.Interrupt) {
		return context.WithCancel(context.Background())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	restored := context.AfterFunc(ctx, stop)
	return ctx, func() { restored(); stop() }
}
