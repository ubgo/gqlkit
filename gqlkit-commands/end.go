package commands

import (
	"context"
	"os"
	"os/signal"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// End ends the program with the exit code App.Run gave. It is os.Exit,
// but for a run Ctrl-C ended (130) it ends the program by the interrupt
// signal itself, which is what a shell looks at: bash goes on with the
// next round of a loop when a program only exits with 130. The shell
// shows 130 either way; a Go program that starts this one sees a signal
// (ExitCode is -1). On Windows, and where the program was started with
// the interrupt ignored, End is os.Exit.
//
//	func main() { commands.End(newApp().Run(os.Args[1:])) }
func End(code int) {
	if code == commandspec.ExitInterrupted && !signal.Ignored(os.Interrupt) {
		raiseInterrupt()
	}
	os.Exit(code)
}

// interruptible is the context of a run, ended by the first Ctrl-C (the
// run then ends in order, exit 130). A second one kills the program,
// should a hook or a handler not stop. An interrupt the program was
// started to ignore stays ignored: a shell starts a script's background
// job (cmd &) so, since the Ctrl-C at the terminal is not meant for it.
func interruptible() (ctx context.Context, done func()) {
	if signal.Ignored(os.Interrupt) {
		return context.Background(), func() {}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	restored := context.AfterFunc(ctx, stop)
	return ctx, func() { restored(); stop() }
}
