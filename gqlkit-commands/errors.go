package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The error codes of this package. App.ExitCodes may give each an exit code.
const (
	// CodeError is a failure without a code of its own: exit 1.
	CodeError = "error"
	// CodeUsage is a command used wrongly: exit 2.
	CodeUsage = "usage"
	// CodeUnavailable is a server that could not be reached: exit 1.
	CodeUnavailable = "unavailable"
	// CodeConfirm is a question nobody could be asked (contrib/confirm): exit 2.
	CodeConfirm = "confirmation_required"
	// CodeDeclined is a question answered with no (contrib/confirm): exit 1,
	// always.
	CodeDeclined = "declined"
)

// Error is a failure of a command. Run writes it to stderr as one JSON line.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Exit is the exit code.
	Exit int `json:"exit"`
}

// Error is the message.
func (e *Error) Error() string { return e.Message }

// Exit is an error with an exit code; 0 takes the code's from
// App.ExitCodes. One with no message ends the program without a word, for a
// command that ran another program.
func Exit(exit int, code, message string) error {
	return &Error{Code: code, Message: message, Exit: exit}
}

// Usage is an error of the person using the command.
func Usage(format string, args ...any) error { return Exit(0, CodeUsage, fmt.Sprintf(format, args...)) }

// ErrDryRun is what Send returns after it printed the request.
var ErrDryRun = errors.New("dry run: nothing was sent")

// Run runs the command line and returns the program's exit code.
func (a *App) Run(root *cobra.Command, args []string) int {
	for code, exit := range a.ExitCodes {
		if exit < 1 || exit > 255 {
			panic(fmt.Sprintf("commands: ExitCodes[%q] is %d: an exit code is 1 to 255", code, exit))
		}
	}
	if root.Annotations[ran] != "" {
		panic("commands: the root command ran before and still has the flags of that run (a -y too): build a new one for each run")
	}
	root.Annotations = map[string]string{ran: "yes"}
	a.stdinFor = ""
	root.SetArgs(args)
	root.SetIn(a.In())
	root.SetOut(a.Out())
	root.SetErr(a.Err())
	root.SilenceErrors, root.SilenceUsage = true, true
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd(args...)
	// What cobra refuses before a command starts is wrong use.
	started := false
	a.prepare(root, &started)
	err := root.Execute()
	if err == nil || errors.Is(err, ErrDryRun) {
		return 0
	}
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: CodeError, Message: withoutValue(err)}
		if e.Message == "" {
			e.Message = "an error without a message"
		}
		if !started {
			e.Code = CodeUsage
			// cobra repeats the word, which may be a secret pasted by mistake.
			if strings.HasPrefix(e.Message, "unknown command ") {
				e.Message = "no such command, or a word too many; see --help"
			}
		}
	}
	shown := *e
	if shown.Exit == 0 {
		shown.Exit = a.exitCode(shown.Code)
	}
	if shown.Exit < 1 || shown.Exit > 255 { // the system would keep a part of it
		shown.Exit = 1
	}
	if shown.Message != "" {
		line, _ := json.Marshal(shown)
		_, _ = fmt.Fprintln(a.Err(), string(line))
	}
	return shown.Exit
}

// ran marks a root command that Run ran.
const ran = "gqlkit-commands/ran"

// prepare walks the commands before a run: it panics on a mistake of the
// program, and makes a wrong word below any group wrong use, where cobra
// prints the help and exits with 0.
func (a *App) prepare(c *cobra.Command, started *bool) {
	checkHidden(c)
	c.Flags().VisitAll(func(f *pflag.Flag) { // the help shows the default the program set
		if v := f.Value.String(); !f.Changed && v != "[]" {
			f.DefValue = v
		}
	})
	if c.Name() == "help" && c.Run != nil { // cobra's own takes any word
		root := c.Parent()
		c.Args = func(_ *cobra.Command, args []string) error {
			if _, rest, err := root.Find(args); err != nil || len(rest) > 0 {
				return errors.New("no such command; see --help")
			}
			return nil
		}
	}
	if c.HasParent() && c.HasSubCommands() && !c.Runnable() {
		c.Args = cobra.ArbitraryArgs
		c.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return Usage("%s has no such command; see %s --help", cmd.CommandPath(), cmd.CommandPath())
			}
			return cmd.Help()
		}
	}
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error { *started = true; return run(cmd, args) }
	}
	names := map[string]bool{}
	for _, sub := range c.Commands() {
		for _, name := range append([]string{sub.Name()}, sub.Aliases...) {
			if names[name] && name != "help" {
				panic(fmt.Sprintf("commands: %q has two commands %q, and only one would run", c.CommandPath(), name))
			}
			names[name] = true
		}
		a.prepare(sub, started)
	}
}

// withoutValue is the error without what was typed as a value: behind a flag
// that takes none it may be a secret.
func withoutValue(err error) string {
	var value *pflag.InvalidValueError
	var unknown *pflag.NotExistError
	var syntax *pflag.InvalidSyntaxError
	switch {
	case errors.As(err, &value):
		return "--" + value.GetFlag().Name + ": " + strings.ReplaceAll(value.Unwrap().Error(), strconv.Quote(value.GetValue()), "the value")
	case errors.As(err, &unknown) && unknown.GetSpecifiedShortnames() != "":
		return "unknown flag -" + unknown.GetSpecifiedName()[:1]
	case errors.As(err, &syntax):
		return "a flag is written as --name or --name=value"
	}
	return err.Error()
}

func (a *App) exitCode(code string) int {
	if exit := a.ExitCodes[code]; exit != 0 {
		return exit
	}
	if code == CodeUsage || code == CodeConfirm {
		return 2
	}
	return 1
}
