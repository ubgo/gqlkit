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

// whenKilled calls restore when a signal that ends the program arrives (a
// timeout, a closed terminal), before it does: a terminal left without echo
// shows nothing of what is typed next. The signal then ends the program as
// it would have. Where the app catches it itself and goes on, the wait is
// ended instead (ended): the terminal shows what is typed again. One the
// program was started to ignore (nohup) stays ignored. stop ends the watch.
func whenKilled(restore, ended func()) (stop func()) {
	ch, stopped := make(chan os.Signal, 1), make(chan struct{})
	for _, s := range []os.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		if !signal.Ignored(s) {
			signal.Notify(ch, s)
		}
	}
	raise := func(s os.Signal) {
		restore()
		signal.Stop(ch)
		if sig, ok := s.(syscall.Signal); ok && syscall.Kill(syscall.Getpid(), sig) == nil {
			time.Sleep(raiseWait)
		}
		ended()
	}
	go func() {
		select {
		case s := <-ch:
			raise(s)
		case <-stopped:
			select {
			case s := <-ch: // it came with the answer
				raise(s)
			default:
			}
		}
	}()
	return func() { signal.Stop(ch); close(stopped) }
}
