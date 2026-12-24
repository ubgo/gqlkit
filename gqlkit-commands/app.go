package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

// App is a generated command list on an app's root command.
type App struct {
	root *cobra.Command
	set  Settings
	opts Options
	// flags are the runner's flags of each command.
	flags map[*cobra.Command]*runnerFlags
	// own are the generated commands, describe and api.
	own []*cobra.Command
	run *run
	// program says that the command runs a program of the person's.
	program atomic.Bool
}

// New starts an app; the generated Mount calls it.
func New(root *cobra.Command, set Settings, opts Options) (*App, error) {
	if opts.Send == nil {
		return nil, errors.New("commands: Options.Send is missing")
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	for _, name := range set.RootFlags {
		if root.PersistentFlags().Lookup(name) == nil {
			return nil, fmt.Errorf("commands: RootFlags names --%s, and the root has no such persistent flag", name)
		}
	}
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetFlagErrorFunc(flagError)
	return &App{root: root, set: set, opts: opts, flags: map[*cobra.Command]*runnerFlags{}}, nil
}

// CheckCode refuses a generated Code struct with a nil function, naming it.
func CheckCode[C any](code C) error {
	v := reflect.ValueOf(code)
	var missing []string
	for i := range v.NumField() {
		if v.Field(i).IsNil() {
			missing = append(missing, v.Type().Field(i).Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("cmdlist.Code lacks %s", strings.Join(missing, ", "))
	}
	return nil
}

// Add puts the generated commands, describe and api on the root, and refuses
// a flag or a command that the app already has.
func (a *App) Add(cmds ...*cobra.Command) error {
	if a.set.Describe != nil {
		cmds = append(cmds, a.describeCommand())
	}
	if a.set.RawAPI {
		cmds = append(cmds, a.apiCommand())
	}
	var faults []error
	taken := map[string]*cobra.Command{}
	for _, c := range a.root.Commands() {
		for _, name := range append(c.Aliases, c.Name()) {
			taken[name] = c
		}
	}
	for _, c := range cmds {
		for _, name := range append(c.Aliases, c.Name()) {
			switch own := taken[name]; {
			case own == nil:
			case own.Name() == name:
				faults = append(faults, fmt.Errorf("commands: the app has a command %s of its own; rename one", name))
			default:
				faults = append(faults, fmt.Errorf("commands: the app's own command %s is called %s too; rename one", own.Name(), name))
			}
		}
		each(c, func(c *cobra.Command) { faults = append(faults, a.clashes(c)...) })
	}
	if len(faults) > 0 {
		return errors.Join(faults...)
	}
	a.own = append(a.own, cmds...)
	a.root.AddCommand(cmds...)
	a.helpOnly()
	a.everywhere() // and at the start of a run, for what the app adds later
	return nil
}

// clashes are the flags of c that a flag of the app's root would hide.
func (a *App) clashes(c *cobra.Command) (faults []error) {
	of := a.root.PersistentFlags()
	c.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if of.Lookup(f.Name) != nil || f.Shorthand != "" && of.ShorthandLookup(f.Shorthand) != nil {
			faults = append(faults, fmt.Errorf("commands: %s: --%s clashes with a flag of the app; rename one, the command's in a generator hook", c.CommandPath(), f.Name))
		}
	})
	return faults
}

// each calls do for a command and every one under it.
func each(c *cobra.Command, do func(*cobra.Command)) {
	do(c)
	for _, sub := range c.Commands() {
		each(sub, do)
	}
}

// Group is a command that only holds others.
func (a *App) Group(name, summary string, aliases ...string) *cobra.Command {
	return &cobra.Command{
		Use: name, Short: summary, Aliases: aliases,
		// Without these cobra prints the help and exits 0 for a mistyped name.
		Args: Words(0),
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
}

// Run makes run what cmd does. words are the words after the command's name,
// also those after "--".
func (a *App) Run(cmd *cobra.Command, run func(c *Ctx, words []string) error) {
	cmd.RunE = func(cmd *cobra.Command, words []string) error {
		c := a.run.newCtx(cmd)
		if err := c.typedRight(); err != nil {
			return err
		}
		if err := c.flags.check(a); err != nil {
			return err
		}
		if err := run(c, words); !nilPointer(err) {
			return err
		}
		return nil
	}
}

// Execute runs the program with args and returns its exit code, for End. An App
// runs once: its flags keep what was typed, a --yes too, so a second call is
// refused. Mount a new root command for each.
func (a *App) Execute(args []string) int {
	if a.run != nil {
		return newRun(context.Background(), a, args).finish(internal("this App has run, and its flags still hold what was typed; mount a new one for each Execute"))
	}
	ctx, done := interruptible(func() bool { return a.program.Load() && childRuns() })
	defer done()
	defer catchSigpipe()()
	a.run = newRun(ctx, a, args)
	a.root.SetArgs(args)
	a.root.SetIn(a.run.in)
	a.root.SetOut(a.run.out)
	a.root.SetErr(a.opts.Stderr)
	a.cobraBuiltins()
	a.everywhere()
	return a.run.finish(a.run.endDryRun(a.execute()))
}

func (a *App) execute() (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = panicked(p)
		}
	}()
	if args := a.run.args; len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		for _, c := range a.own {
			each(c, completes)
		}
		if a.completesLetter(args) {
			return nil
		}
	}
	// cobra passes over an empty word (an unset "$CMD") on its way to a command,
	// and prints the help where it finds none.
	var blank []string
	for _, word := range a.run.args {
		blank = append(blank, cmpText(word, " "))
	}
	found, _, missed := a.root.Find(a.run.args)
	if at, _, err := a.root.Find(blank); missed == nil && (err != nil || at != found) {
		return unknownCommand(at, "")
	}
	if i := slices.Index(a.run.args, "--"); missed == nil && !found.Runnable() && i >= 0 && i+1 < len(a.run.args) {
		return unknownCommand(found, a.run.args[i+1]) // cobra prints the help
	}
	a.root.SetArgs(a.shortsGivenEmpty(a.run.args))
	cmd, err := a.root.ExecuteContextC(a.run.ctx)
	// cobra quotes the word a command of the app's own does not take, which may
	// be a pasted secret. Only where it could be a mistyped command is it shown.
	if err == nil {
		return nil
	}
	rest, unknown := strings.CutPrefix(err.Error(), "unknown command ")
	quoted, _ := strconv.QuotedPrefix(rest)
	switch word, _ := strconv.Unquote(quoted); {
	case !unknown || !strings.HasPrefix(rest, fmt.Sprintf("%s for %q", quoted, cmd.CommandPath())):
		return err
	case !cmd.HasSubCommands():
		return usage("%s takes no words", cmd.CommandPath())
	default:
		return unknownCommand(cmd, word)
	}
}

// Root is the app's root command.
func (a *App) Root() *cobra.Command { return a.root }

// terminal says which streams are terminals.
func (a *App) terminal() Terminal {
	if a.opts.Terminal != nil {
		return *a.opts.Terminal
	}
	is := func(stream any) bool {
		f, ok := stream.(*os.File)
		return ok && term.IsTerminal(int(f.Fd()))
	}
	return Terminal{In: is(a.opts.Stdin), Out: is(a.opts.Stdout), Err: is(a.opts.Stderr)}
}

// nameOf is a command's name without the program's: "widget get".
func (a *App) nameOf(cmd *cobra.Command) string {
	return strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), a.root.CommandPath()), " ")
}

// commandShape is what the name of a command looks like, and a key or a password
// seldom does.
var commandShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// unknownCommand names the word a person typed, to show a typing mistake, but
// only when it can be one.
func unknownCommand(cmd *cobra.Command, word string) error {
	named := ""
	if commandShape.MatchString(word) {
		named = strconv.Quote(word) + " "
	}
	return usage("unknown command %sfor %s; run `%s --help` to list them", named, cmd.CommandPath(), cmd.CommandPath())
}

// helpOnly makes `help` with a word that is no command exit 2; cobra's own
// prints the general help and exits 0.
func (a *App) helpOnly() {
	a.root.InitDefaultHelpCmd()
	for _, c := range a.root.Commands() {
		if c.Name() == "help" && c.Args == nil {
			c.Args = func(_ *cobra.Command, words []string) error {
				if at, rest, err := a.root.Find(words); err != nil {
					return unknownCommand(a.root, words[0])
				} else if len(rest) > 0 {
					return unknownCommand(at, rest[0])
				}
				return nil
			}
		}
	}
}

// Words accepts at most n words after the command's name.
func Words(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, words []string) error {
		if err := switchesFirst(cmd); err != nil {
			return err
		}
		switch {
		case len(words) <= n:
			return nil
		case cmd.HasSubCommands():
			return unknownCommand(cmd, words[0])
		}
		return usage("%s takes %d word(s), got %d", cmd.CommandPath(), n, len(words))
	}
}

// AnyWords accepts any number of words: the last positional argument is a list.
func AnyWords() cobra.PositionalArgs {
	return func(cmd *cobra.Command, _ []string) error { return switchesFirst(cmd) }
}

// WordsThenCommand accepts at most n words, then "--" and another command.
func WordsThenCommand(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, words []string) error {
		if err := switchesFirst(cmd); err != nil {
			return err
		}
		if at := cmd.ArgsLenAtDash(); at >= 0 {
			words = words[:at]
		}
		if len(words) > n {
			return usage("%s takes %d word(s) before --, got %d; put the program to run after --", cmd.CommandPath(), n, len(words))
		}
		return nil
	}
}
