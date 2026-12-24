package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"golang.org/x/term"
)

// Handler runs a custom command (mode add or replace).
type Handler func(ctx *Ctx) error

// Wrapper runs around a generated command (mode wrap); next runs it.
type Wrapper func(ctx *Ctx, next func() (*Result, error)) (*Result, error)

// Hook runs before each request is sent or after each answer arrives, for
// the commands the list's Hooks settings switch it on for.
type Hook func(ctx *HookCtx) error

// Renderer writes a "go" kind output format to its writer. Ctx.Print inside
// it is an internal error: the print it draws would wait for itself.
type Renderer = output.Renderer

// HookOption changes how a hook is registered.
type HookOption int

// Hook options.
const (
	// NeedsSecrets gives a hook the real secrets, in the variables, the
	// answer's data and its errors, instead of a redacted copy.
	NeedsSecrets HookOption = iota + 1
	// AddsFields says an after hook adds fields an output format reads (a
	// computed column). On the commands it runs for, a format that reads a
	// field the request lacks is then judged by the answer the hook leaves,
	// after the request was sent (exit 12 if the field is still missing).
	// Without it the format is refused before anything is sent (exit 2).
	AddsFields
)

// Sender sends one GraphQL request and returns the answer. It is the app's:
// the server address, the token, headers, retries and timeouts are its
// business. cmd is the running command (nil for a lookup made outside one),
// so the sender can read the app's own flags (--host, --profile). A
// returned *Error keeps its exit code; any other error is exit 8
// (unavailable). A GraphQL error belongs in Response.Errors, not in err.
// A sender that does not send through HTTPSender calls MarkSecret with its
// token, so an error that quotes it does not show it.
type Sender func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error)

// ValueFunc gives a named value (List.Values: a workspace id, a project
// slug, an id looked up from them) from the app: its own flags, config
// file, env vars, a project file, or a lookup it makes with Query. ok is
// false when the app has none. It is asked after the value's flag and
// before its default and fallback. The text is the value itself, never a
// file to read ("@path") or stdin ("-"). A returned error stops the command (a
// *Error keeps its exit code); return Query's ErrDryRun as it is, so a dry
// run lists the lookup instead of sending it.
type ValueFunc func(ctx context.Context, cmd *cobra.Command, name string) (value string, ok bool, err error)

// FlagName renames, shortens or turns off one translation flag, or (with
// Everywhere, --yes only) mounts it on every command.
type FlagName = commandspec.FlagSetting

// Terminal says which of stdin, stdout and stderr are terminals.
type Terminal struct{ In, Out, Err bool }

// Options is what the app gives Mount.
type Options struct {
	// Send sends every request (required). HTTPSender is a small default.
	Send Sender
	// Value fills values from the app's settings (optional).
	Value ValueFunc
	// Flags renames, shortens or turns off translation flags, keyed by
	// their default names (commandspec.FlagOutput, FlagJSON, FlagJQ,
	// FlagSelect, FlagDryRun, FlagAll, FlagLimit, FlagYes, FlagConfirm,
	// FlagShowSecrets, FlagNoHeaders). Everywhere on FlagYes mounts --yes
	// (and -y) on every command, so scripts can always pass it: the
	// generated ones, the root, groups, describe, api, cobra's help and
	// completion, and the app's own commands. A command that already has
	// a flag of that name or short form keeps its own and gets none; a
	// list command whose NoFlags names it, and the bare group that runs
	// it, get none.
	// Mount adds it to the commands under the root at that moment, and
	// Run once more before it runs, so a command the app adds between
	// Mount and Run gets it too; one added while a command runs does not.
	Flags map[string]FlagName
	// ClashPrefix is put before a translation flag's name on a command
	// whose own API argument takes that name (the argument keeps it):
	// "cli-" by default, so the runner's --output there is --cli-output.
	ClashPrefix string
	// MaskSecrets, when it returns true, masks every secret field in every
	// output format for this run, over --show-secrets and a command whose
	// Secrets is SecretsShow (an export that prints values on purpose).
	// Raw answers (api graphql, a custom command's c.Print of a value) are
	// masked by field name in this mode and by default. The app decides
	// when (an environment variable, a flag of its own): an agent's mode
	// that never puts a secret into its transcript. Nil: off.
	MaskSecrets func() bool
	// Version is shown by describe.
	Version string
	// Stdin, Stdout and Stderr default to the process's.
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// Terminal overrides terminal detection (tests).
	Terminal *Terminal
	// Now is the clock (tests); time.Now when nil.
	Now func() time.Time
}

// App is a command list mounted on an app's root command.
type App struct {
	list *commandspec.List
	root *cobra.Command
	opts Options
	inv  *invocation

	in     io.Reader
	out    io.Writer
	errOut io.Writer
	// stdout is the app's stdout as given (terminal detection); out
	// writes to it through pipe.
	stdout io.Writer
	pipe   *closedOut
	now    func() time.Time
	// limits are how much is read for one input (a test makes them small).
	limits readLimits
	// clashPrefix is Options.ClashPrefix or its default.
	clashPrefix string

	handlers  map[string]Handler
	wrappers  map[string]Wrapper
	hooks     map[string]hookReg
	renderers map[string]output.Renderer
}

type hookReg struct {
	fn      Hook
	secrets bool
	adds    bool
}

// Mount adds the generated commands of list (the List function commandgen
// generates), with their groups, the translation flags and the describe
// and api commands, under the app's own root command. The root keeps its
// own flags and commands (sign-in, --host, --profile); a name or flag of
// the list that clashes with one of them fails here, naming both, so it is
// renamed in a generator hook or in Options.Flags. Mount works on its
// own copy of the list (commandspec.Clone), filled with its defaults
// (commandspec.FillList); one with no App.Name takes the root's name. The
// list given is never changed, so one list may be mounted any number of
// times, from goroutines at once too. Run the app with App.Run.
func Mount(root *cobra.Command, list *commandspec.List, opts Options) (*App, error) {
	if root == nil {
		return nil, errors.New(errPrefix + "Mount needs the app's root command")
	}
	if list == nil {
		return nil, errors.New(errPrefix + "Mount needs a command list")
	}
	if opts.Send == nil {
		return nil, errors.New(errPrefix + "Options.Send is required: the app sends every request")
	}
	opts.Send, opts.Value = soundSender(opts.Send), soundValue(opts.Value)
	list = commandspec.Clone(list)
	if list.App.Name == "" {
		list.App.Name = root.Name()
	}
	commandspec.FillList(list)
	if err := commandspec.ValidateList(list); err != nil {
		return nil, fmt.Errorf(errPrefix+"command list: %w", err)
	}
	if err := commandspec.CheckFlagSettings(opts.Flags); err != nil {
		return nil, errors.New(errPrefix + err.Error())
	}
	a := &App{
		limits: defaultLimits,
		list:   list, root: root, opts: opts,
		in: opts.Stdin, out: opts.Stdout, errOut: opts.Stderr, now: opts.Now,
		handlers:  map[string]Handler{},
		wrappers:  map[string]Wrapper{},
		hooks:     map[string]hookReg{},
		renderers: map[string]output.Renderer{},
	}
	if a.in == nil {
		a.in = os.Stdin
	}
	if a.out == nil {
		a.out = os.Stdout
	}
	// Terminal detection reads the stream as given; every write goes
	// through closedOut, which notices a reader that stopped.
	a.stdout, a.pipe = a.out, &closedOut{w: a.out}
	a.out = a.pipe
	if a.errOut == nil {
		a.errOut = os.Stderr
	}
	if a.now == nil {
		a.now = time.Now
	}
	a.clashPrefix = opts.ClashPrefix
	if a.clashPrefix == "" {
		a.clashPrefix = commandspec.ClashPrefix
	}
	if err := commandspec.CheckClashPrefix(a.clashPrefix); err != nil {
		return nil, errors.New(errPrefix + "Options." + err.Error())
	}
	yieldFlags(root, list, opts.Flags, a.clashPrefix)
	if err := checkGlobalArgs(list, opts.Flags, a.clashPrefix); err != nil {
		return nil, err
	}
	a.inv = newInvocation(a, context.Background())
	if err := a.inv.mount(root); err != nil {
		return nil, err
	}
	return a, nil
}

// MustMount is Mount that panics on an error: the list is generated code,
// so a failure is a build error a test catches.
func MustMount(root *cobra.Command, list *commandspec.List, opts Options) *App {
	a, err := Mount(root, list, opts)
	if err != nil {
		panic(err)
	}
	return a
}

// everywhere reports whether the app set a translation flag Everywhere:
// one a command outside the list takes (commandspec.MountFlags).
func (a *App) everywhere() bool {
	return len(commandspec.MountFlags(commandspec.MountInput{List: a.list, Flags: a.opts.Flags}).Mounted()) > 0
}

// Root is the app's root command.
func (a *App) Root() *cobra.Command { return a.root }

// Handle registers the handler of a custom command (mode add or replace, as
// the list declares it) by the command's name.
func (a *App) Handle(name string, h Handler) { a.handlers[name] = soundHandler(h) }

// Wrap registers a wrapper around the generated command name, declared
// with mode "wrap".
func (a *App) Wrap(name string, w Wrapper) { a.wrappers[name] = soundWrapper(w) }

// Hook registers a hook by the name the list's Hooks settings use.
func (a *App) Hook(name string, h Hook, opts ...HookOption) {
	a.hooks[name] = hookReg{fn: soundHook(h), secrets: slices.Contains(opts, NeedsSecrets), adds: slices.Contains(opts, AddsFields)}
}

// Format registers the renderer of a FormatGo output format by its Name.
func (a *App) Format(name string, r Renderer) { a.renderers[name] = soundRenderer(r) }

func isTTY(v any) bool {
	f, ok := v.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// stream names one of the app's three streams.
type stream int

const (
	stdin stream = iota
	stdout
	stderr
)

// tty reports whether a stream is a terminal; Options.Terminal, when set,
// answers instead (tests, and apps that know better).
func (a *App) tty(s stream) bool {
	if t := a.opts.Terminal; t != nil {
		return [...]bool{t.In, t.Out, t.Err}[s]
	}
	return isTTY([...]any{a.in, a.stdout, a.errOut}[s])
}

// drifted writes the error line of a list and Go registrations that
// differ: a build mistake of the app, not of the person, so one line,
// exit 1 (internal), before anything runs.
func (a *App) drifted() (int, bool) {
	err := a.registrations()
	if err == nil {
		return 0, false
	}
	e, code := a.inv.errorLine(err)
	a.writeErrorLine(e, a.tty(stderr))
	return code, true
}

// Run runs the app's root command with args (without the program name) and
// returns the exit code. Any failure, from the app's own commands too, is
// written as one JSON line on stderr ({"code","message","exit"}), and a
// refused command line never echoes its arguments (a pasted secret stays
// out of logs). Run once per Mount. End ends the program with the code.
func (a *App) Run(args []string) int {
	if code, drifted := a.drifted(); drifted {
		return code
	}
	ctx, done := interruptible()
	defer done()
	inv := a.inv
	ctx = context.WithValue(ctx, runKey{}, &inv.seen.carried)
	inv.ctx = ctx
	for _, o := range inv.onces {
		o.given = false
	}
	inv.argv = args
	inv.seen.words = append(inv.seen.words, args...)
	root, completing := a.root, completionRequest(args)
	a.prepareRoot(args, completing)
	args = inv.commandFirst(root, args)
	root.SetArgs(append([]string{}, args...)) // never nil: cobra then reads os.Args
	inv.noteJSONEnums(root, args)
	soundCommands(root)
	started := false
	markStarted(root, &started)
	defer catchSigpipe()()
	if completing {
		words, refused := inv.refuseCompletion(root, args)
		if refused {
			return commandspec.ExitOK
		}
		root.SetArgs(words)
	}
	cmd, err := inv.runRoot(ctx, root, args)
	closed, failed := a.pipe.stopped()
	if failed != nil && (err == nil || !isOurs(err) && (!started || errors.Is(err, failed))) {
		// cobra's help drops the failed write, and so may a command of the
		// app's; its version ends before any command ran.
		err = inv.outputFailed(failed)
	}
	if err == nil || closed {
		// A reader of stdout that stopped reading (| head -1) chose to:
		// the run ends quietly with exit 0, whatever failed after.
		return commandspec.ExitOK
	}
	if cmd == nil {
		cmd, _, _ = root.Find(args)
	}
	inv.seen.ran(cmd)
	if !started && !isOurs(err) {
		// cobra refused the command line before any command ran: an
		// unknown command or a wrong number of arguments. Its message
		// quotes the argument, which may be a pasted secret, so say what
		// is wrong without it.
		err = argsFailure(cmd, err)
	}
	if !isOurs(err) {
		if broken := flagRuleFailure(cmd, err); broken != nil {
			err = broken
		}
	}
	if ctx.Err() != nil {
		err = inv.interrupted()
	}
	e, code := inv.errorLine(inv.doubt.explainWord(err))
	if e != nil {
		a.writeErrorLine(e, a.tty(stderr))
	}
	return code
}

// prepareRoot gives the app's root command what a run needs: the streams,
// cobra's own commands with the runner's flags, and the runner's checks of
// the command line.
func (a *App) prepareRoot(args []string, completing bool) {
	inv, root := a.inv, a.root
	// The streams first: cobra's completion command keeps the output it
	// finds when it is made.
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	if a.everywhere() {
		// Commands the app added after Mount, and cobra's help and
		// completion commands (cobra adds them when it runs, and keeps
		// them if they are there), take the Everywhere flags too.
		root.InitDefaultHelpCmd()
		root.InitDefaultCompletionCmd(args...)
		inv.mountEverywhere(root)
	}
	if completing {
		inv.prepareCompletion(root)
	}
	refuseUnknownHelp(root)
	// cobra adds its completion command when it runs; added here, it and
	// any group the app added after Mount refuse an unknown word too.
	root.InitDefaultCompletionCmd(args...)
	groupsRefuseArgs(root)
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return flagFailure(c, err) })
}

// execute runs the command line. A panic in the app's code (a handler, a
// wrapper, a hook, Send, Value, a resolver, a Go format, a completion)
// ends the run as an internal error, exit 1, with no stack trace and
// nothing of the panic's value: it may hold a secret or a path.
func execute(ctx context.Context, root *cobra.Command) (cmd *cobra.Command, err error) {
	defer func() {
		if recover() != nil {
			cmd, err = nil, panicked()
		}
	}()
	return root.ExecuteContextC(ctx)
}

// cobraHelpUse and cobraHelpShort tell cobra's own help command from one
// the app set with SetHelpCommand.
const (
	cobraHelpUse   = "help [command]"
	cobraHelpShort = "Help about any command"
)

// refuseUnknownHelp makes cobra's help command refuse a topic that is no
// command (`help nope`) with a usage error, exit 2 and the JSON line,
// instead of printing "Unknown help topic" and the root's help with exit
// 0. The word is named only when it has a command name's shape
// (userWord). A help command of the app's own is left alone.
func refuseUnknownHelp(root *cobra.Command) {
	root.InitDefaultHelpCmd()
	help := childNamed(root, "help")
	if help == nil || help.Use != cobraHelpUse || help.Short != cobraHelpShort || help.Run == nil || help.RunE != nil {
		return
	}
	show := help.Run
	help.RunE = func(c *cobra.Command, args []string) error {
		if cmd, rest, err := c.Root().Find(args); err != nil || cmd == nil || len(rest) > 0 {
			word := ""
			switch {
			case len(rest) > 0:
				word = rest[0]
			case err != nil:
				word = unknownWord(err)
			}
			if userWord(word).partText() != "" {
				return usage("no help topic%s; run `%s --help` to list the commands", userWord(word), specText(root.Name()))
			}
			return usage("no help topic of that name; run `%s --help` to list the commands", specText(root.Name()))
		}
		show(c, args)
		return nil
	}
}

// markStarted sets *started when cobra gets past the command line and runs
// a command's persistent pre-run, which comes after its argument checks.
// Cobra runs only the nearest persistent pre-run of the command it runs, so
// every command that has one is wrapped, and the root always: otherwise an
// app command with its own would have its errors read as a refused command
// line.
func markStarted(c *cobra.Command, started *bool) {
	for _, sub := range c.Commands() {
		markStarted(sub, started)
	}
	pre, preRun := c.PersistentPreRunE, c.PersistentPreRun
	if c.HasParent() && pre == nil && preRun == nil {
		return
	}
	c.PersistentPreRun = nil
	c.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		*started = true
		switch {
		case pre != nil:
			return pre(cmd, args)
		case preRun != nil:
			preRun(cmd, args)
		}
		return nil
	}
}

// isOurs reports whether err is already an *Error or a silent exit.
func isOurs(err error) bool {
	var e *Error
	var x *exitError
	return errors.As(err, &e) || errors.As(err, &x)
}

// sortedKeys is a map's keys in order.
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// yieldFlags takes away the flag a positional argument only keeps beside
// its word (Arg.FlagYields) where the app or the runner, under the app's
// settings, has a flag of that name. The generator cannot know either, and
// an app that ran before the argument had a flag must run after it. Help,
// describe and completion read the list this leaves.
func yieldFlags(root *cobra.Command, list *commandspec.List, set map[string]FlagName, clashPrefix string) {
	for _, c := range list.Commands {
		commandspec.YieldFlags(commandspec.MountInput{List: list, Command: c, Flags: set, ClashPrefix: clashPrefix}, func(name string) bool {
			return appFlag(root, name, "") != ""
		})
	}
}

// checkGlobalArgs refuses an argument the runner's flag fills (a paged
// command's page size, filled by --limit) where the command does not take
// that flag (commandspec.MountFlags: the app turns it off or the command
// drops it): nothing could give the argument. The list was generated
// without the app's settings (commandgen.Config.Flags).
func checkGlobalArgs(list *commandspec.List, set map[string]FlagName, clashPrefix string) error {
	for _, c := range list.Commands {
		m := commandspec.MountFlags(commandspec.MountInput{List: list, Command: c, Flags: set, ClashPrefix: clashPrefix})
		for _, a := range c.Args {
			if a.Global == "" {
				continue
			}
			if _, on := m.Get(a.Global); !on {
				return fmt.Errorf(errPrefix+"%s: argument %s is given by the runner's --%s, which is off here; regenerate the list with commandgen.Config.Flags set to Options.Flags (the argument then keeps its own flag)", c.Name, a.Name, a.Global)
			}
		}
	}
	return nil
}

// runRoot runs root with the command line, after the check for a
// mistyped command word followed by flags (unknownVerb), which cobra would
// report as an unknown flag of the group's list command.
func (inv *invocation) runRoot(ctx context.Context, root *cobra.Command, args []string) (*cobra.Command, error) {
	if err := inv.doubt.refuseBothWays(); err != nil {
		return root, err
	}
	if cmd, err := inv.unknownVerb(root, args); err != nil {
		return cmd, err
	}
	return execute(ctx, root)
}
