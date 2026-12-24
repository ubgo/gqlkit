package commands

import (
	"errors"

	"github.com/spf13/cobra"
)

// errStub is what every part of the contract returns until it is written.
var errStub = errors.New("commands: not written yet")

// App is a generated command list on an app's root command.
type App struct {
	root *cobra.Command
	set  Settings
	opts Options
}

// New starts an app; the generated Mount calls it.
func New(root *cobra.Command, set Settings, opts Options) (*App, error) {
	return &App{root: root, set: set, opts: opts}, errStub
}

// CheckCode refuses a generated Code struct with a nil function, naming it.
func CheckCode(code any) error { return errStub }

// Add puts the generated commands, describe and api on the root, and refuses
// a flag or a command that the app already has.
func (a *App) Add(cmds ...*cobra.Command) error { return errStub }

// Group is a command that only holds others.
func (a *App) Group(name, summary string, aliases ...string) *cobra.Command {
	return &cobra.Command{Use: name, Short: summary, Aliases: aliases}
}

// Rename gives one of the runner's flags another name on cmd, "cli-output,o"
// with a short form, because an argument of the API has its own. It is called
// before the flag is added.
func (a *App) Rename(cmd *cobra.Command, flag, name string) {}

// Run makes run what cmd does. words are the words after the command's name,
// also those after "--".
func (a *App) Run(cmd *cobra.Command, run func(c *Ctx, words []string) error) {}

// Asks gives cmd the flag --yes, which answers Ctx.Confirm.
func (a *App) Asks(cmd *cobra.Command) {}

// DryRun gives a command written in Go the flag --dry-run. Output gives it to
// a generated one.
func (a *App) DryRun(cmd *cobra.Command) {}

// Execute runs the program with args and returns its exit code, for End.
func (a *App) Execute(args []string) int { return ExitAPIError }

// Root is the app's root command.
func (a *App) Root() *cobra.Command { return a.root }

// Words accepts at most n words after the command's name.
func Words(n int) cobra.PositionalArgs {
	return func(*cobra.Command, []string) error { return errStub }
}

// AnyWords accepts any number of words: the last positional argument is a list.
func AnyWords() cobra.PositionalArgs {
	return func(*cobra.Command, []string) error { return errStub }
}

// WordsThenCommand accepts at most n words, then "--" and another command.
func WordsThenCommand(n int) cobra.PositionalArgs {
	return func(*cobra.Command, []string) error { return errStub }
}

// End ends the program with the exit code of Execute. After Ctrl-C it ends by
// the signal, which is what stops a shell's loop.
func End(code int) {}
