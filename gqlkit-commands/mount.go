package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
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

// Renderer writes a "go" kind output format.
type Renderer = output.Renderer

// HookOption changes how a hook is registered.
type HookOption int

// NeedsSecrets gives a hook the real secret variables instead of a
// redacted copy.
const NeedsSecrets HookOption = 1

// Sender sends one GraphQL request and returns the answer. It is the app's:
// the server address, the token, headers, retries and timeouts are its
// business. cmd is the running command (nil for a lookup made outside one),
// so the sender can read the app's own flags (--host, --profile). A
// returned *Error keeps its exit code; any other error is exit 8
// (unavailable). A GraphQL error belongs in Response.Errors, not in err.
type Sender func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error)

// ValueFunc gives a named value (List.Values: a workspace id, a project
// slug, an id looked up from them) from the app: its own flags, config
// file, env vars, a project file, or a lookup it makes with Query. ok is
// false when the app has none. It is asked after the value's flag and
// before its default and fallback. A returned error stops the command (a
// *Error keeps its exit code); return Query's ErrDryRun as it is, so a dry
// run lists the lookup instead of sending it.
type ValueFunc func(ctx context.Context, cmd *cobra.Command, name string) (value string, ok bool, err error)

// FlagName renames, shortens or turns off one translation flag.
type FlagName = commandspec.FlagSetting

// clashPrefixPattern keeps a clash name a plain long flag.
var clashPrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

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
	// FlagSelect, FlagDryRun, FlagAll, FlagLimit, FlagYes,
	// FlagShowSecrets, FlagNoHeaders).
	Flags map[string]FlagName
	// ClashPrefix is put before a translation flag's name on a command
	// whose own API argument takes that name (the argument keeps it):
	// "cli-" by default, so the runner's --output there is --cli-output.
	ClashPrefix string
	// MaskSecrets, when it returns true, masks every secret field in every
	// output format for this run, over --show-secrets and a command's
	// "secrets": "show" (an export that prints values on purpose), and
	// fields named like a secret field in raw API answers. The app decides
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
	now    func() time.Time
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
}

// Mount adds the generated commands of list (the List function commandgen
// generates), with their groups, the translation flags and the describe
// and api commands, under the app's own root command. The root keeps its
// own flags and commands (sign-in, --host, --profile); a name or flag of
// the list that clashes with one of them fails here, naming both, so it is
// renamed in a generator hook or in Options.Flags. A list with no
// App.Name takes the root's name. Run the app with App.Run.
func Mount(root *cobra.Command, list *commandspec.List, opts Options) (*App, error) {
	if root == nil {
		return nil, errors.New("gqlkit-commands: Mount needs the app's root command")
	}
	if list == nil {
		return nil, errors.New("gqlkit-commands: Mount needs a command list")
	}
	if opts.Send == nil {
		return nil, errors.New("gqlkit-commands: Options.Send is required: the app sends every request")
	}
	l := list
	if l.App.Name == "" {
		l.App.Name = root.Name()
	}
	commandspec.FillList(l)
	if err := commandspec.ValidateList(l); err != nil {
		return nil, fmt.Errorf("gqlkit-commands: command list: %w", err)
	}
	for k := range opts.Flags {
		if !slices.Contains(commandspec.GlobalFlagValues, k) {
			return nil, fmt.Errorf("gqlkit-commands: Options.Flags[%q] is not a translation flag (one of %s)", k, strings.Join(commandspec.GlobalFlagValues, ", "))
		}
	}
	a := &App{
		list: l, root: root, opts: opts,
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
	if !clashPrefixPattern.MatchString(a.clashPrefix) {
		return nil, fmt.Errorf("gqlkit-commands: Options.ClashPrefix %q must start with a letter and hold only lowercase letters, digits and hyphens (\"cli-\", \"x-\")", opts.ClashPrefix)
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

// List returns the mounted command list (read-only).
func (a *App) List() *commandspec.List { return a.list }

// Root is the app's root command.
func (a *App) Root() *cobra.Command { return a.root }

// Add registers the handler of a custom command declared with mode "add".
func (a *App) Add(name string, h Handler) { a.handlers[name] = h }

// Replace registers the handler of a custom command declared with mode
// "replace"; name is the custom command's name.
func (a *App) Replace(name string, h Handler) { a.handlers[name] = h }

// Wrap registers a wrapper around the generated command name, declared
// with mode "wrap".
func (a *App) Wrap(name string, w Wrapper) { a.wrappers[name] = w }

// Hook registers a hook by the name the list's Hooks settings use.
func (a *App) Hook(name string, h Hook, opts ...HookOption) {
	a.hooks[name] = hookReg{fn: h, secrets: slices.Contains(opts, NeedsSecrets)}
}

// Format registers a renderer for a {"kind": "go"} output format.
func (a *App) Format(name string, r Renderer) { a.renderers[name] = r }

// Check compares the custom commands, wrappers, hooks and go formats the
// list declares with the ones registered in Go, both ways. Run calls it
// first and panics on a mismatch; call it from a test to catch one early.
func (a *App) Check() error {
	var declared, registered []string
	for _, c := range a.list.Commands {
		if c.Custom == nil {
			continue
		}
		switch c.Custom.Mode {
		case commandspec.ModeWrap:
			declared = append(declared, "wrap "+c.Name)
		default:
			declared = append(declared, c.Custom.Mode+" "+c.Name)
		}
	}
	for name := range a.handlers {
		mode := commandspec.ModeAdd
		if c := a.list.Command(name); c != nil && c.Custom != nil {
			mode = c.Custom.Mode
		}
		registered = append(registered, mode+" "+name)
	}
	for name := range a.wrappers {
		registered = append(registered, "wrap "+name)
	}
	hookNames := map[string]bool{}
	for _, h := range append(slices.Clone(a.list.Hooks.Before), a.list.Hooks.After...) {
		hookNames[h.Hook] = true
	}
	for name := range hookNames {
		declared = append(declared, "hook "+name)
	}
	for name := range a.hooks {
		registered = append(registered, "hook "+name)
	}
	for _, f := range a.list.Output.Formats {
		if f.Kind == commandspec.FormatGo {
			declared = append(declared, "format "+f.Name)
		}
	}
	for _, c := range a.list.Commands {
		if c.Output == nil {
			continue
		}
		for _, f := range c.Output.Define {
			if f.Kind == commandspec.FormatGo {
				declared = append(declared, "format "+f.Name)
			}
		}
	}
	for name := range a.renderers {
		registered = append(registered, "format "+name)
	}
	slices.Sort(declared)
	slices.Sort(registered)
	declared = slices.Compact(declared)
	if slices.Equal(declared, registered) {
		return nil
	}
	var missing, extra []string
	for _, d := range declared {
		if !slices.Contains(registered, d) {
			missing = append(missing, d)
		}
	}
	for _, r := range registered {
		if !slices.Contains(declared, r) {
			extra = append(extra, r)
		}
	}
	return fmt.Errorf("gqlkit-commands: the command list and the Go registrations differ; declared but not registered: %v; registered but not declared: %v", missing, extra)
}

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
	return isTTY([...]any{a.in, a.out, a.errOut}[s])
}

// Run runs the app's root command with args (without the program name) and
// returns the exit code. Any failure, from the app's own commands too, is
// written as one JSON line on stderr ({"code","message","exit"}), and a
// refused command line never echoes its arguments (a pasted secret stays
// out of logs). Run once per Mount.
func (a *App) Run(args []string) int {
	if err := a.Check(); err != nil {
		panic(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	inv := a.inv
	inv.ctx = ctx
	root := a.root
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetArgs(args)
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return usage("%s", safeFlagError(err))
	})
	started := false
	pre := root.PersistentPreRunE
	preRun := root.PersistentPreRun
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		started = true
		switch {
		case pre != nil:
			return pre(cmd, args)
		case preRun != nil:
			preRun(cmd, args)
		}
		return nil
	}
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return commandspec.ExitOK
	}
	if !started && !isOurs(err) {
		// cobra refused the command line before any command ran: an
		// unknown command or a wrong number of arguments. Its message
		// quotes the argument, which may be a pasted secret, so say what
		// is wrong without it.
		err = argsError(cmd, err)
	}
	if ctx.Err() != nil {
		err = &Error{Code: CodeInterrupted, Message: "interrupted", Exit: commandspec.ExitInterrupted}
	}
	e, code := toError(err)
	if e != nil {
		writeError(a.errOut, root.Name(), e, a.tty(stderr))
	}
	return code
}

// argsError rewrites cobra's argument errors without the arguments.
func argsError(cmd *cobra.Command, err error) error {
	path := "the command"
	if cmd != nil {
		path = cmd.CommandPath()
	}
	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "unknown command"):
		if cmd != nil && cmd.HasSubCommands() {
			return usage("unknown command for %s; run `%s --help` to list them", path, path)
		}
		return usage("%s takes no arguments; run `%s --help`", path, path)
	case strings.HasPrefix(msg, "accepts "), strings.HasPrefix(msg, "requires "), strings.HasPrefix(msg, "received "):
		// "accepts 1 arg(s), received 2": counts only, no values.
		return usage("%s %s", path, msg)
	}
	return usage("invalid arguments for %s; run `%s --help`", path, path)
}

// isOurs reports whether err is already an *Error or a silent exit.
func isOurs(err error) bool {
	var e *Error
	var x *exitError
	return errors.As(err, &e) || errors.As(err, &x)
}

// sortedKeys is a map's keys in order.
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
