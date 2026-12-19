package commands

import (
	"context"
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/store"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"golang.org/x/term"
)

// RunnerVersion is this module's version, sent in the User-Agent.
const RunnerVersion = "0.1.0"

// Handler runs a custom command (mode add or replace).
type Handler func(ctx *Ctx) error

// Wrapper runs around a generated command (mode wrap); next runs it.
type Wrapper func(ctx *Ctx, next func() (*Result, error)) (*Result, error)

// Hook runs before each request or after each answer of the commands the
// config switches it on for.
type Hook func(ctx *HookCtx) error

// Renderer writes a "go" kind output format.
type Renderer = output.Renderer

// HookOption changes how a hook is registered.
type HookOption int

// NeedsSecrets gives a hook the real secret variables instead of a
// redacted copy.
const NeedsSecrets HookOption = 1

// App is a command-line app built from a command list.
type App struct {
	list    *commandspec.List
	version string

	in     io.Reader
	out    io.Writer
	errOut io.Writer
	tty    *ttyState

	httpClient *http.Client
	keyring    store.Keyring
	env        map[string]string
	configDir  string
	cwd        string
	now        func() time.Time
	sleep      func(ctx context.Context, d time.Duration) error
	openURL    func(url string) error

	handlers  map[string]Handler
	wrappers  map[string]Wrapper
	hooks     map[string]hookReg
	renderers map[string]output.Renderer
}

type hookReg struct {
	fn      Hook
	secrets bool
}

// ttyState overrides terminal detection (tests).
type ttyState struct{ in, out, err bool }

// Option configures an App.
type Option func(*App)

// WithVersion sets the version shown by `version` and sent in the
// User-Agent (normally set at build time with -ldflags -X).
func WithVersion(v string) Option { return func(a *App) { a.version = v } }

// WithStdio replaces stdin, stdout and stderr.
func WithStdio(in io.Reader, out, errOut io.Writer) Option {
	return func(a *App) { a.in, a.out, a.errOut = in, out, errOut }
}

// WithHTTPClient replaces the HTTP client (tests, proxies).
func WithHTTPClient(c *http.Client) Option { return func(a *App) { a.httpClient = c } }

// WithKeyring replaces the OS keychain (tests).
func WithKeyring(k store.Keyring) Option { return func(a *App) { a.keyring = k } }

// WithEnv replaces the process environment (tests).
func WithEnv(env map[string]string) Option { return func(a *App) { a.env = env } }

// WithConfigDir sets the folder for profiles and credentials (tests).
func WithConfigDir(dir string) Option { return func(a *App) { a.configDir = dir } }

// WithDir sets the folder the project file search starts in (tests).
func WithDir(dir string) Option { return func(a *App) { a.cwd = dir } }

// WithTerminal says which of stdin, stdout and stderr are terminals,
// instead of asking the OS (tests).
func WithTerminal(in, out, err bool) Option {
	return func(a *App) { a.tty = &ttyState{in, out, err} }
}

// WithClock replaces the clock and the sleep used between retries (tests).
func WithClock(now func() time.Time, sleep func(ctx context.Context, d time.Duration) error) Option {
	return func(a *App) { a.now, a.sleep = now, sleep }
}

// WithBrowser replaces how device login opens the verification page.
func WithBrowser(open func(url string) error) Option { return func(a *App) { a.openURL = open } }

// New parses and checks a command list. It panics on a malformed list: the
// list is embedded at build time, so this is a build error caught by tests.
func New(list []byte, opts ...Option) *App {
	l, err := commandspec.ParseList(list)
	if err != nil {
		panic(err)
	}
	a := &App{
		list:      l,
		version:   l.App.Version,
		in:        os.Stdin,
		out:       os.Stdout,
		errOut:    os.Stderr,
		keyring:   store.SystemKeyring{},
		now:       time.Now,
		sleep:     sleepCtx,
		openURL:   openBrowser,
		handlers:  map[string]Handler{},
		wrappers:  map[string]Wrapper{},
		hooks:     map[string]hookReg{},
		renderers: map[string]output.Renderer{},
	}
	for _, o := range opts {
		o(a)
	}
	return a
}

// List returns the parsed command list (read-only).
func (a *App) List() *commandspec.List { return a.list }

// Add registers the handler of a custom command declared with mode "add".
func (a *App) Add(name string, h Handler) { a.handlers[name] = h }

// Replace registers the handler of a custom command declared with mode
// "replace"; name is the custom command's name.
func (a *App) Replace(name string, h Handler) { a.handlers[name] = h }

// Wrap registers a wrapper around the generated command name, declared
// with mode "wrap".
func (a *App) Wrap(name string, w Wrapper) { a.wrappers[name] = w }

// Hook registers a hook by the name the config's hooks section uses.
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

// getenv reads the app's environment.
func (a *App) getenv(k string) string {
	if a.env != nil {
		return a.env[k]
	}
	return os.Getenv(k)
}

// prefixed is <PREFIX>_<suffix>.
func (a *App) prefixed(suffix string) string { return a.list.App.EnvPrefix + "_" + suffix }

// dir is the config folder: <PREFIX>_CONFIG_DIR, app.configDir, else the
// platform's user config folder.
func (a *App) dir() string {
	if d := a.getenv(a.prefixed(commandspec.EnvConfigDir)); d != "" {
		return d
	}
	if a.configDir != "" {
		return a.configDir
	}
	if d := a.list.App.ConfigDir; d != "" {
		return expandHome(d, a.getenv("HOME"))
	}
	if x := a.getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, a.list.App.Name)
	}
	if runtime.GOOS == "windows" {
		if ad := a.getenv("AppData"); ad != "" {
			return filepath.Join(ad, a.list.App.Name)
		}
	}
	home := a.getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".config", a.list.App.Name)
}

func expandHome(p, home string) string {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if p == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}

// store is the saved-login and profile store.
func (a *App) store() *store.Store {
	mode := a.list.Auth.Store
	if m := a.getenv(a.prefixed(commandspec.EnvStore)); slices.Contains(commandspec.StoreValues, m) {
		mode = m
	}
	return &store.Store{Dir: a.dir(), Mode: mode, Service: a.list.Auth.KeychainService, Keyring: a.keyring}
}

// client is the HTTP client: the given one, else one with the connect
// timeout from server.connectTimeout.
func (a *App) client() *http.Client {
	if a.httpClient != nil {
		return a.httpClient
	}
	ct := a.list.Server.ConnectTimeout.Duration
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: ct, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = ct
	a.httpClient = &http.Client{Transport: tr}
	return a.httpClient
}

func isTTY(v any) bool {
	f, ok := v.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func (a *App) stdinTTY() bool {
	if a.tty != nil {
		return a.tty.in
	}
	return isTTY(a.in)
}

func (a *App) stdoutTTY() bool {
	if a.tty != nil {
		return a.tty.out
	}
	return isTTY(a.out)
}

func (a *App) stderrTTY() bool {
	if a.tty != nil {
		return a.tty.err
	}
	return isTTY(a.errOut)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run runs the app with the given arguments (without the program name) and
// returns the exit code.
func (a *App) Run(args []string) int {
	if err := a.Check(); err != nil {
		panic(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	inv := newInvocation(a, ctx)
	root := inv.buildTree()
	root.SetArgs(args)
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return commandspec.ExitOK
	}
	if !inv.started && !isOurs(err) {
		// cobra refused the command line before any command ran: an
		// unknown command or a wrong number of arguments. Its message
		// quotes the argument, which may be a pasted secret (S3), so say
		// what is wrong without it.
		err = argsError(cmd, err)
	}
	if ctx.Err() != nil {
		err = &Error{Code: CodeInterrupted, Message: "interrupted", Exit: commandspec.ExitInterrupted}
	}
	e, code := toError(err)
	if e != nil {
		if e.Exit == commandspec.ExitUnauthenticated && inv.tokenDone && inv.token == "" {
			// The server refused a request that carried no token: say how
			// to give one, which the server's own sentence cannot.
			e.Message += " " + a.noTokenHint()
		}
		writeError(a.errOut, a.list.App.Name, e, a.stderrTTY())
	}
	return code
}

// noTokenHint says how to give a token, for a refusal of a request sent
// without one.
func (a *App) noTokenHint() string {
	ways := []string{}
	if slices.Contains(a.list.App.Builtins, commandspec.BuiltinLogin) {
		ways = append(ways, "run `"+a.list.App.Name+" login`")
	}
	if slices.Contains(a.list.Auth.Sources, commandspec.SourceEnv) && a.list.Auth.Env != "" {
		ways = append(ways, "set "+a.list.Auth.Env)
	}
	if slices.Contains(a.list.Auth.Sources, commandspec.SourceStdin) {
		ways = append(ways, "pass --"+commandspec.FlagTokenStdin)
	}
	if len(ways) == 0 {
		return "(no token was sent)"
	}
	if len(ways) > 1 {
		ways[len(ways)-1] = "or " + ways[len(ways)-1]
	}
	return "(no token was sent: " + strings.Join(ways, ", ") + ")"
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
