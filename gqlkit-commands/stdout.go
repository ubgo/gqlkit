package commands

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// stdout is the app's stdout as a run writes it. It notices a reader that
// stopped reading (acme widget list --all | head -1), which is no failure, and
// keeps any other failed write (a full disk): it ends the run as output_failed,
// whichever code dropped the error.
type stdout struct {
	mu     sync.Mutex // each write is whole
	ctx    context.Context
	w      io.Writer
	closed atomic.Bool
	failed atomic.Pointer[error]
}

// writeWait is how long an interrupted run waits for a write nobody reads.
const writeWait = 200 * time.Millisecond

// piece is the most that is written at once, so Ctrl-C ends a long output.
const piece = 64 << 10

func (o *stdout) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	done := 0
	for {
		if o.closed.Load() {
			return done, io.ErrClosedPipe
		}
		if err := o.ctx.Err(); err != nil {
			return done, err
		}
		n, err := o.one(p[done:min(len(p), done+piece)])
		if done += n; err != nil || done >= len(p) {
			return done, err
		}
	}
}

// one writes a piece. A pipe nobody reads may block it for ever, so Ctrl-C
// leaves it behind.
func (o *stdout) one(p []byte) (int, error) {
	type result struct {
		n   int
		err error
	}
	written := make(chan result, 1)
	go func() {
		var got result
		defer func() { written <- got }()
		defer func() {
			if p := recover(); p != nil {
				got.err = panicked(p) // a writer of the app's
			}
		}()
		got.n, got.err = o.w.Write(p)
	}()
	var r result
	select {
	case r = <-written:
	case <-o.ctx.Done():
		select {
		case r = <-written:
		case <-time.After(writeWait):
			return 0, o.ctx.Err()
		}
	}
	switch {
	case r.err == nil:
	case readerGone(r.err):
		o.closed.Store(true)
	default:
		o.failed.Store(&r.err)
	}
	return r.n, r.err
}

// readerGone is whether a write failed because the reader of a pipe left.
func readerGone(err error) bool {
	var no syscall.Errno
	return errors.Is(err, syscall.EPIPE) || errors.As(err, &no) && pipeClosed(no)
}
