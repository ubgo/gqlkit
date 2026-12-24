package commands

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
)

// Ctx is one run of one command. It is not a context.Context: give code that
// takes one Ctx.Context.
type Ctx struct {
	// Context ends on Ctrl-C, SIGTERM and SIGHUP.
	Context context.Context
	// Cmd is the running command.
	Cmd            *cobra.Command
	Stdin          io.Reader
	Stdout, Stderr io.Writer

	app   *App
	run   *run
	flags *runnerFlags
	// wrapping is set in a wrapped command: whether its request was sent.
	wrapping *atomic.Bool
}

// DryRun is whether --dry-run was given.
func (c *Ctx) DryRun() bool { return c.flags.dryRun.on() }

// MaskSecrets is whether Options.MaskSecrets is on.
func (c *Ctx) MaskSecrets() bool { return c.app.opts.MaskSecrets != nil && c.app.opts.MaskSecrets() }

// Mask is the text a masked value prints as.
func (c *Ctx) Mask() string { return c.app.set.Mask }

// IsTerminal is whether stdin is a terminal.
func (c *Ctx) IsTerminal() bool { return c.app.terminal().In }

// Now is the app's clock.
func (c *Ctx) Now() time.Time { return c.app.opts.Now() }

// SplitCommand splits the words of a command with WordsThenCommand at "--".
func (c *Ctx) SplitCommand(words []string) (before, command []string) {
	at := c.Cmd.ArgsLenAtDash()
	if at < 0 {
		return words, nil
	}
	return words[:at], words[at:]
}

// Handle runs a command written in Go, once every flag typed was read.
func Handle[In any](c *Ctx, f func(*Ctx, In) error, in In) error {
	if err := c.allRead(); err != nil {
		return err
	}
	return f(c, in)
}

// Wrap runs the app's Go around a generated command, once every flag typed was
// read. next sends the request and prints the answer. A second call sends
// nothing: it gives the error of the first, or one of its own after a good one.
func Wrap[A any](c *Ctx, args A, f func(c *Ctx, args A, next func() error) error, next func() error) error {
	if err := c.allRead(); err != nil {
		return err
	}
	var sent atomic.Bool
	var one sync.Mutex
	var failed error
	c.wrapping = &sent
	return f(c, args, func() error {
		one.Lock()
		defer one.Unlock()
		if failed == nil && !sent.Swap(true) {
			failed = next()
		} else if failed == nil {
			return internal("the wrapper of %s calls next a second time, which would send the request again", c.app.nameOf(c.Cmd))
		}
		return failed
	})
}
