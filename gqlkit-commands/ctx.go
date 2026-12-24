package commands

import (
	"context"
	"io"
	"time"

	"github.com/spf13/cobra"
)

// Ctx is one run of one command. It is not a context.Context: give code that
// takes one Ctx.Context.
type Ctx struct {
	// Context ends on Ctrl-C.
	Context context.Context
	// Cmd is the running command.
	Cmd            *cobra.Command
	Stdin          io.Reader
	Stdout, Stderr io.Writer

	app *App
}

// Do sends a generated operation. A nil Result with a nil error is a dry run,
// which printed the request.
func (c *Ctx) Do(op *Operation, vars map[string]any) (*Result, error) { return nil, errStub }

// Query sends a document of the app's own and decodes the answer's data into
// out (when not nil). A dry run prints the request and leaves out as it is.
func (c *Ctx) Query(doc string, vars map[string]any, out any) error { return errStub }

// Lookup is Query for a value a command needs: one query, sent once a run for
// the same document and variables. A dry run lists it and returns ErrDryRun.
func (c *Ctx) Lookup(doc string, vars map[string]any, out any) error { return errStub }

// Print writes v in the chosen format, after --jq. A *Result is masked as its
// operation says; any other value is printed as it is, so the handler masks.
func (c *Ctx) Print(v any) error { return errStub }

// Confirm asks a yes-or-no question. --yes answers it; without that and
// without a terminal it is exit 10.
func (c *Ctx) Confirm(question string) error { return errStub }

// ReadSecret reads a secret from stdin when fromStdin is true (the value of a
// flag like --key-stdin), else from a prompt that shows nothing typed.
func (c *Ctx) ReadSecret(prompt string, fromStdin bool) (string, error) { return "", errStub }

// MarkSecret hides s in everything this run prints but answers.
func (c *Ctx) MarkSecret(s string) {}

// DryRun is whether --dry-run was given.
func (c *Ctx) DryRun() bool { return false }

// MaskSecrets is whether Options.MaskSecrets is on.
func (c *Ctx) MaskSecrets() bool { return false }

// Mask is the text a masked value prints as.
func (c *Ctx) Mask() string { return c.app.set.Mask }

// IsTerminal is whether stdin is a terminal.
func (c *Ctx) IsTerminal() bool { return false }

// Now is the app's clock.
func (c *Ctx) Now() time.Time { return time.Now() }

// SplitCommand splits the words of a command with WordsThenCommand at "--".
func (c *Ctx) SplitCommand(words []string) (before, command []string) { return words, nil }

// MarkSecret is Ctx.MarkSecret for a Sender, which has the run's context only.
func MarkSecret(ctx context.Context, values ...string) {}

// Handle runs a command written in Go, once every flag typed was read.
func Handle[In any](c *Ctx, f func(*Ctx, In) error, in In) error { return errStub }

// Wrap runs the app's Go around a generated command, once every flag typed
// was read.
func Wrap(c *Ctx, f func(*Ctx, func() (*Result, error)) (*Result, error), next func() (*Result, error)) (*Result, error) {
	return nil, errStub
}
