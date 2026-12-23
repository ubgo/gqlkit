package commands

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"syscall"
)

// closedOut is the app's stdout as the runner writes it: it notices a
// reader that stopped reading (`acme todo list --all | head -1`). Its
// first write after that fails, every later one fails at once without
// writing, and Run ends the run with exit 0 and nothing on stderr: the
// reader chose to stop, so it is no failure, the same for every format
// and whether the answer is streamed or collected. A streamed --all asks
// for no further page.
// Any other failed write (a full disk) is kept in failed: an error that is
// it, whichever command returned it, ends the run as output_failed.
type closedOut struct {
	// mu keeps each write whole: goroutines of a handler share the writer.
	mu     sync.Mutex
	w      io.Writer
	closed atomic.Bool
	failed atomic.Pointer[error]
	// stuck: a write Ctrl-C left behind may never end (nobody reads a full
	// pipe), so nothing waits for mu any more.
	stuck atomic.Bool
}

// stopped is whether the reader is gone, and the write that failed for
// another reason. It waits for no write.
func (o *closedOut) stopped() (closed bool, failed error) {
	if err := o.failed.Load(); err != nil {
		failed = *err
	}
	return o.closed.Load(), failed
}

// between runs fn while nothing is written.
func (o *closedOut) between(fn func()) {
	if !o.stuck.Load() {
		o.mu.Lock()
		defer o.mu.Unlock()
	}
	fn()
}

func (o *closedOut) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	n, err := o.w.Write(p)
	err = appError(err)
	switch {
	case err == nil:
	case readerGone(err):
		o.closed.Store(true)
	default:
		o.failed.Store(&err)
	}
	return n, err
}

// readerGone reports whether a write failed because the reader of a
// pipe closed it (EPIPE; on Windows a broken or closing pipe).
func readerGone(err error) bool {
	if errors.Is(err, syscall.EPIPE) {
		return true
	}
	var no syscall.Errno
	return errors.As(err, &no) && pipeClosedErrno(no)
}
