package commands

import (
	"bufio"
	"context"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// globals holds the parsed translation flags.
type globals struct {
	output      string
	json        bool
	jq          string
	selectSet   string
	all         bool
	limit       int
	yes         bool
	dryRun      bool
	showSecrets bool
	noHeaders   bool
}

// invocation is the state of one run: parsed flags and per-run caches.
type invocation struct {
	app  *App
	ctx  context.Context
	list *commandspec.List
	g    globals
	// cmd is the running cobra command, handed to Send and Value.
	cmd *cobra.Command
	// written is the document when the person wrote (part of) it: api
	// graphql, --select. Masking follows its aliases.
	written    string
	stdin      *bufio.Reader // over the app's stdin, made on first use (reader)
	stdinTaken string        // the input that read all of stdin, so a second one is refused
	stdinText  string        // what it read

	flags Flags // the running command's flags

	values   map[string]resolvedValue
	resolved map[string]any
	lookups  []dryLookup // dry-run: requests a real run would make first
	// answers caches lookup answers by document and variables, so values
	// whose fallbacks share one query send it once per run.
	answers map[string]any
	// ours are the group commands the runner made (an app's own command
	// of the same name is a clash).
	ours map[*cobra.Command]bool
}

func newInvocation(a *App, ctx context.Context) *invocation {
	return &invocation{app: a, ctx: ctx, list: a.list, values: map[string]resolvedValue{}, resolved: map[string]any{}, answers: map[string]any{}, ours: map[*cobra.Command]bool{}}
}

// flag is a translation flag's name and short form; on is false when the
// app turned it off.
func (inv *invocation) flag(name string) (string, string, bool) {
	return commandspec.FlagFor(inv.app.opts.Flags, name)
}
