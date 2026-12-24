package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A print runs on a goroutine of its own, so that Ctrl-C can leave it. What
// its Go format asks for counts as asked by the goroutine that prints: a
// format that wants the value being looked up around the print is a circle,
// not a wait for ever.
func TestPrintStandsForItsCaller(t *testing.T) {
	t.Parallel()
	var ctx *Ctx
	var told error // the run does not show a format's error
	a, errOut := circleApp(t, parallelList(t), 1, func(_ *commandspec.List, o *Options) {
		o.Value = func(context.Context, *cobra.Command, string) (string, bool, error) {
			return "", false, ctx.Print("looking")
		}
	})
	a.Format("pair", func(io.Writer, any) error {
		_, _, told = ctx.Value("v0")
		return told
	})
	a.Handle("run", func(c *Ctx) error {
		ctx = c
		_, _, err := c.Value("v0")
		return err
	})
	code, ok := endsInTime(t, "a format in a lookup", a, "run", "-o", "pair")
	if ok && (code != commandspec.ExitOutputFailed || told == nil || !strings.Contains(told.Error(), "needs itself: v0")) {
		t.Errorf("exit %d %s, the format was told %v", code, errOut.String(), told)
	}
}

// blockedOut is a stdout nobody reads: a write waits until free is closed.
type blockedOut struct {
	at   chan struct{} // closed at the first write
	once sync.Once
	free chan struct{}
}

func (b *blockedOut) Write(p []byte) (int, error) {
	b.once.Do(func() { close(b.at) })
	<-b.free
	return len(p), nil
}

// The print Ctrl-C leaves behind holds nothing a later step waits for: the
// handler prints its summary after a format that never ends, and a write
// stuck in a full pipe keeps neither the error line nor the end of the run.
func TestLeftPrintHoldsNothing(t *testing.T) {
	t.Parallel()
	list := parallelList(t)
	free := make(chan struct{})
	t.Cleanup(func() { close(free) })
	cancelled := func(c *Ctx, at <-chan struct{}) {
		run, cancel := context.WithCancel(c.inv.ctx)
		c.inv.ctx = run
		go func() { <-at; cancel() }()
	}

	var out bytes.Buffer
	a, errOut := circleApp(t, list, 0, func(_ *commandspec.List, o *Options) { o.Stdout = &out })
	at := make(chan struct{})
	first := true
	a.Format("pair", func(w io.Writer, _ any) error {
		if first {
			first = false
			close(at)
			<-free
			return nil
		}
		_, err := io.WriteString(w, "summary\n")
		return err
	})
	a.Handle("run", func(c *Ctx) error {
		cancelled(c, at)
		var e *Error
		if err := c.Print("rows"); !errors.As(err, &e) || e.Exit != commandspec.ExitInterrupted {
			t.Errorf("the print Ctrl-C ended gave %v", err)
		}
		return c.Print("summary")
	})
	if code, ok := endsInTime(t, "a format that never ends", a, "run", "-o", "pair"); ok && (code != 0 || out.String() != "summary\n") {
		t.Errorf("exit %d, printed %q, %s", code, out.String(), errOut.String())
	}

	pipe := &blockedOut{at: make(chan struct{}), free: free}
	b, errOut := circleApp(t, list, 0, func(_ *commandspec.List, o *Options) { o.Stdout = pipe })
	b.Handle("run", func(c *Ctx) error {
		cancelled(c, pipe.at)
		err := c.Print("rows")
		c.inv.note("still said")
		return err
	})
	if code, ok := endsInTime(t, "a full pipe", b, "run"); ok && (code != commandspec.ExitInterrupted || !strings.HasPrefix(errOut.String(), "still said\n{")) {
		t.Errorf("exit %d %q", code, errOut.String())
	}
}

// Calls gathered at once share one time, which never moves under one of
// them; a call after them reads the clock again.
func TestCallsGatheredAtOnceShareATime(t *testing.T) {
	t.Parallel()
	clock := time.Unix(0, 0)
	tick := func() time.Time { clock = clock.Add(time.Second); return clock }
	var c callTime
	if _, ok := c.held(); ok {
		t.Error("a time with no call")
	}
	first := c.hold(tick)
	at, _ := c.held()
	second := c.hold(tick)
	first()
	if now, ok := c.held(); !ok || !now.Equal(at) {
		t.Errorf("the time moved from %v to %v (%v) under a call", at, now, ok)
	}
	second()
	defer c.hold(tick)()
	if now, _ := c.held(); now.Equal(at) {
		t.Error("a later call kept the old time")
	}
}

// What an interrupted run says of its changes counts every one: a change
// still on its way may have run, whatever another one did.
func TestInterruptedCountsEveryChange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		open, done int
		want       change
	}{{0, 0, changeNone}, {1, 0, changeSent}, {0, 1, changeRan}, {1, 1, changeSent}} {
		var d runFlags
		d.open.Store(int32(tc.open))
		d.changed.Store(int32(tc.done))
		if got := d.change(); got != tc.want {
			t.Errorf("%d open, %d done: %v, want %v", tc.open, tc.done, got, tc.want)
		}
	}
}
