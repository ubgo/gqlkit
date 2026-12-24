package commands

import (
	"bufio"
	"context"
	"sync"
	"sync/atomic"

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
	confirm     string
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
	// written are the documents written by hand (part of them): api
	// graphql, --select, a custom command's c.Query. Masking follows
	// their aliases.
	written docSet
	// picked is where the secrets of the --select document are.
	picked atomic.Pointer[askedSecrets]
	// did is what the run did so far, cache what it looked up; both are
	// shared by the goroutines of a handler (shared.go).
	did runFlags
	// notWhole are the answers the app's Go code got that are not whole.
	notWhole notWholes
	cache    *runCache
	now      callTime // the time of the calls being gathered (clock)
	// choices are the choices of arguments read so far.
	choices choiceSets
	// busy has the lookups on their way and the print being drawn.
	busy *keyedLock
	// printInside is the error of a print asked for inside the one being
	// drawn, which ends with it whatever the app's code made of it.
	printInside atomic.Pointer[Error]
	// prompting keeps a question and its answer together, and guards the
	// three fields under it.
	prompting  sync.Mutex
	stdin      *bufio.Reader // over the app's stdin, made on first use (reader)
	stdinTaken part          // the input that read all of stdin, so a second one is refused
	stdinText  string        // what it read
	stdinErr   error         // why it did not (tooLong)
	// seen is every value the run took in or got back, which no error
	// line repeats (errors.go).
	seen seen
	// answers are the answers the run got, for what a handler prints of
	// them (maskHeld).
	answers heldAnswers
	// joined are the texts an after hook made with a secret it did not see.
	joined hookJoined
	// printed says a value was printed: the next one is another document
	// (the print's lock guards it, but for a print Ctrl-C left behind).
	printed atomic.Bool

	// paged: the running command pages (--all, --limit), so its answer is
	// the items (stage.lines).
	paged bool
	// handled: the app's Go code runs the command (a handler, a wrapper).
	handled bool
	// asked: the list's own question is behind the run (unsent).
	asked bool
	// question is what a dry run says the run would ask ("": nothing).
	question string
	// unsure is what of it only a real run knows (dryConfirm).
	unsure []string

	argv  []string   // the command line, as given
	doubt *flagDoubt // a flag of it that reads two ways
	flags Flags      // the running command's flags
	// onces are the runner's single-value flags, which refuse a second
	// value in one run (takeOnce).
	onces []*onceValue
	// replaced is the admitted run of the command a handler replaces:
	// Ctx.Call of that command starts from its variables.
	replaced *admitted

	// ours are the group commands the runner made (an app's own command
	// of the same name is a clash).
	ours map[*cobra.Command]bool
	// mounted is the name each translation flag got on each command
	// (renamed by Options.Flags, or moved aside by a clash), so messages
	// name the flag as the person types it.
	mounted map[*cobra.Command]map[string]string
	// flagMounts are the translation flags commandspec.MountFlags gave
	// each command the runner mounted them on (recordFlags writes both
	// maps), as describe reads them.
	flagMounts map[*cobra.Command]commandspec.FlagMount
	// generated are the commands of the list, where translationFlags
	// decided every translation flag (NoFlags included).
	generated map[*cobra.Command]bool
	// specOf is the list's command each generated or custom command was
	// mounted from, so describe finds it by any path that reaches it.
	specOf map[*cobra.Command]*commandspec.Command
	// commandOf is specOf the other way round.
	commandOf map[*commandspec.Command]*cobra.Command
	// groupList is the list command a bare group runs, by group.
	groupList map[*cobra.Command]*commandspec.Command
	// rawAPI is `api graphql` and rawSpec its declaration (nil when off).
	rawAPI  *cobra.Command
	rawSpec *commandspec.Command
	// builtinCmds are the runner's describe and api commands.
	builtinCmds map[*cobra.Command]bool
	// completions register flag value completions; Run calls them only
	// for a completion request (see completeValues).
	completions []func()
}

// completeValues lets shell completion offer values for a flag. cobra
// keeps every registered function in one map for the whole process and
// never drops it, and the flag points into this app, so registering at
// Mount would keep every app ever mounted (tests mount thousands). Run
// registers them when the shell asks for completions.
func (inv *invocation) completeValues(cmd *cobra.Command, flag string, values []string) {
	inv.completions = append(inv.completions, func() {
		registerCompletion(cmd, flag, cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp))
	})
}

// registerCompletion gives a flag its completion unless it has one; it is
// called only for a completion request (completeValues, noFileCompletion).
func registerCompletion(cmd *cobra.Command, flag string, fn cobra.CompletionFunc) {
	if _, has := cmd.GetFlagCompletionFunc(flag); !has {
		_ = cmd.RegisterFlagCompletionFunc(flag, fn)
	}
}

func newInvocation(a *App, ctx context.Context) *invocation {
	inv := &invocation{app: a, ctx: ctx, list: a.list, choices: choiceSets{named: a.list.TypesNamed()}, cache: newRunCache(), ours: map[*cobra.Command]bool{}, generated: map[*cobra.Command]bool{}, specOf: map[*cobra.Command]*commandspec.Command{}, commandOf: map[*commandspec.Command]*cobra.Command{}, groupList: map[*cobra.Command]*commandspec.Command{}, builtinCmds: map[*cobra.Command]bool{}, mounted: map[*cobra.Command]map[string]string{}, flagMounts: map[*cobra.Command]commandspec.FlagMount{}}
	inv.busy = newKeyedLock(func() error { return inv.interrupted() })
	return inv
}

// flagText is a translation flag as the running command mounted it
// ("--force" for a renamed --yes); ok is false when the command does not
// have it (turned off, or not added there).
func (inv *invocation) flagText(flag string) (string, bool) {
	name, ok := inv.mounted[inv.cmd][flag]
	if !ok {
		return "--" + flag, false
	}
	return "--" + name, true
}

// flagName is flagText without the ok, for messages about a flag that was
// given (so it is mounted).
func (inv *invocation) flagName(flag string) string {
	s, _ := inv.flagText(flag)
	return s
}
