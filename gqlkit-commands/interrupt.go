package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"sync"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Ctrl-C while a run works. The request, a prompt and a read from stdin or
// a file end with the run's context; what computes and writes the output
// (--jq, a format, a Go renderer) knows no context, so the output stage
// runs it through a gate, which leaves it behind.

// change is what became of the changes (mutations) a run sent.
type change int

const (
	changeNone change = iota
	changeSent        // sent, and not (yet) answered as done
	changeRan         // every one answered with no error
)

// change is what a run that ends now says of its changes.
func (d *runFlags) change() change {
	switch {
	case d.open.Load() > 0:
		return changeSent
	case d.changed.Load():
		return changeRan
	}
	return changeNone
}

// stops is the context that ends what the runner does for the running
// command. The app's Go code (a handler, a wrapper) decides itself what it
// does after a Ctrl-C (print a summary, undo something), so what it asks
// for once the run was interrupted still runs.
func (inv *invocation) stops() context.Context {
	if inv.handled && inv.ctx.Err() != nil {
		return context.WithoutCancel(inv.ctx)
	}
	return inv.ctx
}

// gate is stdout for one print: it lets nothing through once ctx ended.
type gate struct {
	ctx context.Context
	w   io.Writer
	mu  sync.Mutex // held while a piece is written
	mid bool       // what was written last did not end its line
}

// gatePiece is the most a gate writes at once: Ctrl-C ends a long output
// between two pieces, at a line end where the piece has one.
const gatePiece = 64 << 10

func (g *gate) Write(p []byte) (int, error) {
	n := 0
	for {
		piece := p[n:]
		if len(piece) > gatePiece {
			piece = piece[:gatePiece]
			if end := bytes.LastIndexByte(piece, '\n'); end >= 0 {
				piece = piece[:end+1]
			}
		}
		m, err := g.piece(piece)
		if n += m; err != nil || n >= len(p) {
			return n, err
		}
	}
}

func (g *gate) piece(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := g.w.Write(p)
	if n > 0 {
		g.mid = p[n-1] != '\n'
	}
	return n, err
}

// gateWait is how long an interrupted run waits for the piece being
// written: longer, and nobody reads the output.
const gateWait = 200 * time.Millisecond

// shut waits for the piece being written. mid is whether the output stopped
// inside a line, stuck whether the piece is still being written.
func (g *gate) shut() (mid, stuck bool) {
	for end := time.Now().Add(gateWait); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if g.mu.TryLock() {
			defer g.mu.Unlock()
			return g.mid, false
		}
	}
	return false, true
}

// printing runs one print of the output stage, which writes to the gate it
// is given, until Ctrl-C: the run then ends at once and leaves the print
// behind (it stops at its next write). A panic or a runtime.Goexit (a
// test's t.Fatal in a renderer) in it is the caller's. A print is whole:
// another goroutine's waits for it, but never for one left behind.
func (s *stage) printing(print func() error) error {
	ctx := s.inv.stops()
	unlock, err := s.inv.busy.lock(ctx, waitKey{kind: waitPrint})
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Code == commandspec.CodeInternal {
			s.inv.printInside.Store(e)
		}
		return err
	}
	defer unlock()
	err = s.drawn(ctx, print)
	if inside := s.inv.printInside.Swap(nil); inside != nil && ctx.Err() == nil {
		return inside
	}
	return err
}

// drawn is printing without its lock.
func (s *stage) drawn(ctx context.Context, print func() error) error {
	g := &gate{ctx: ctx, w: s.inv.app.out}
	s.ctx, s.out = ctx, g
	if ctx.Done() == nil {
		return print()
	}
	var failed error
	var panicked any
	ended := false // print returned, or panicked
	done := make(chan struct{})
	me := goroutineID()
	go func() {
		defer close(done)
		defer s.inv.busy.standFor(me)()
		defer func() {
			if !ended {
				panicked = recover()
				ended = panicked != nil
			}
		}()
		failed = print()
		ended = true
	}()
	select {
	case <-done:
	case <-ctx.Done():
		mid, stuck := g.shut()
		select {
		case <-done: // it had just ended
		default:
			s.inv.busy.leave(me) // the print goes on alone, if it does
			if stuck {
				s.inv.app.pipe.stuck.Store(true)
			}
			if mid && s.inv.app.tty(stdout) && s.inv.app.tty(stderr) {
				s.inv.endLine()
			}
			return s.inv.interrupted()
		}
	}
	switch {
	case panicked != nil:
		panic(panicked)
	case !ended:
		runtime.Goexit()
	case failed != nil && ctx.Err() != nil:
		return s.inv.interrupted()
	}
	return failed
}
