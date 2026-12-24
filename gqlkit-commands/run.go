package commands

import (
	"bufio"
	"context"
	"sync"
	"sync/atomic"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// run is one Execute of the program: what it knows and what it has done.
type run struct {
	app     *App
	ctx     context.Context
	args    []string
	dry     bool // --dry-run
	out     *stdout
	secrets secretSet
	// change is what became of the run's last mutation (changeNone, ...).
	change atomic.Int32
	// holes is the error an answer came with, so a row of it may be null.
	holes atomic.Pointer[Error]
	// declined is what the last question gave, nil for a yes.
	declined atomic.Pointer[error]
	// missed is why a lookup of the running fill failed.
	missed atomic.Pointer[error]
	// lastChange is what failed in the app's Go and was not made up for.
	lastChange atomic.Pointer[failedChange]

	// asking keeps one question, and one reader of stdin, at a time.
	asking  sync.Mutex
	in      *bufio.Reader
	inTaken string // what read stdin: "--file"

	// looking keeps one lookup at a time, so two that ask the same send one.
	looking sync.Mutex
	lookups map[string]looked

	// plan is what a dry run has to say beside the request.
	planning sync.Mutex
	planned  []string // the lookups a real run sends, as JSON
	question string
	// unsure: the app could not say whether the question is asked.
	unsure bool
	// awaited are the paths of values a lookup would give.
	awaited []string
	// planShown: the plan was printed with a request.
	planShown bool
	// rootRead are the root flags the app's Go has read.
	rootRead map[string]bool

	printing sync.Mutex
	printed  bool
}

// looked is what became of a lookup: an answer, or why none came.
type looked struct {
	resp *Response
	err  error
}

func newRun(ctx context.Context, a *App, args []string) *run {
	r := &run{app: a, args: args, lookups: map[string]looked{}, rootRead: map[string]bool{}, in: bufio.NewReader(a.opts.Stdin)}
	r.ctx = context.WithValue(ctx, runKey{}, r)
	r.secrets = secretSet{ctx: r.ctx, forms: map[string]bool{}, starts: map[string]bool{}}
	r.out = &stdout{ctx: r.ctx, w: a.opts.Stdout}
	return r
}

func (r *run) newCtx(cmd *cobra.Command) *Ctx {
	f := r.app.flagsOf(cmd)
	r.dry = f.dryRun.on()
	return &Ctx{Context: r.ctx, Cmd: cmd, Stdin: r.in, Stdout: r.out, Stderr: r.app.opts.Stderr, app: r.app, run: r, flags: f}
}

// note tells the person something that is no failure.
func (r *run) note(text string) {
	_, _ = r.app.opts.Stderr.Write([]byte("note: " + output.OneLine(r.secrets.hide(text)) + "\n"))
}
