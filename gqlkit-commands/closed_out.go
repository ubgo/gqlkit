package commands

import (
	"errors"
	"io"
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
type closedOut struct {
	w      io.Writer
	closed atomic.Bool
}

func (o *closedOut) Write(p []byte) (int, error) {
	if o.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	n, err := o.w.Write(p)
	if err != nil && readerGone(err) {
		o.closed.Store(true)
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
