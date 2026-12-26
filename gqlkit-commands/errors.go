package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	// CodeInterrupted is Ctrl-C at a hidden prompt (contrib/secret): exit 130.
	CodeInterrupted = "interrupted"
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
func Usage(format string, args ...any) error {
	if len(args) > 0 {
		format = fmt.Sprintf(format, args...)
	}
	return Exit(0, CodeUsage, format)
}

// ErrDryRun is what Send returns after it printed the request.
var ErrDryRun = errors.New("dry run: nothing was sent")

// Run runs the command line and returns the program's exit code.
func (a *App) Run(root *cobra.Command, args []string) int {
	a.stdinFor = ""
	root.SetArgs(append([]string{}, args...)) // nil would be those of the process
	root.SetIn(a.In())
	root.SetOut(a.Out())
	root.SetErr(a.Err())
	root.SilenceErrors, root.SilenceUsage = true, true
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd(args...)
	// What cobra refuses before a command starts is wrong use.
	started := false
	prepare(root, &started)
	var wrongWord *cobra.Command // beside --help, which cobra takes for a wish
	help, flagError := root.HelpFunc(), root.FlagErrorFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		if c.HasSubCommands() && c.Flags().NArg() > 0 {
			wrongWord = c
			return
		}
		help(c, args)
	})
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		var unknown *pflag.NotExistError
		if c.HasSubCommands() && c.Flags().NArg() > 0 {
			return noSuchCommand(c)
		}
		if c.Annotations[group] != "" && errors.As(err, &unknown) {
			return Usage("%s holds commands and has no flag --%s: write the command first and its flags behind it; see %s --help", c.CommandPath(), unknown.GetSpecifiedName(), c.CommandPath())
		}
		return flagError(c, err)
	})
	err := root.Execute()
	if wrongWord != nil && err == nil {
		err = noSuchCommand(wrongWord)
	}
	if err == nil || errors.Is(err, ErrDryRun) {
		return 0
	}
	err = withoutValue(err)
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: CodeError, Message: err.Error()}
		if e.Message == "" {
			e.Message = "an error without a message"
		}
		if !started {
			e.Code = CodeUsage
			// cobra repeats the word, which may be a secret pasted by mistake.
			if strings.HasPrefix(e.Message, "unknown command ") {
				e.Message = "no such command, or a word too many; see --help"
				if slices.Contains(args, "true") || slices.Contains(args, "false") {
					e.Message += " (a yes or no flag is written with a =, as --force=false)"
				}
			}
		}
	}
	shown := *e
	if shown.Exit == 0 {
		shown.Exit = a.exitCode(shown.Code)
	}
	if shown.Message != "" {
		line, _ := json.Marshal(shown)
		_, _ = fmt.Fprintln(a.Err(), visible(string(line)))
	}
	return shown.Exit
}

// prepare walks the commands before a run: it makes a wrong word below any
// group wrong use, where cobra prints the help and exits with 0.
func prepare(c *cobra.Command, started *bool) {
	c.InitDefaultHelpFlag()                 // else cobra takes the word behind --help for its value
	if c.Name() == "help" && c.Run != nil { // cobra's own takes any word
		root := c.Parent()
		c.Args = func(_ *cobra.Command, args []string) error {
			if _, rest, err := root.Find(args); err != nil || len(rest) > 0 {
				return errors.New("no such command; see --help")
			}
			return nil
		}
	}
	if c.HasParent() && c.HasSubCommands() && c.Args == nil {
		c.Args = cobra.NoArgs
	}
	if c.HasParent() && c.HasSubCommands() && !c.Runnable() {
		c.Annotations = map[string]string{group: "yes"}
		c.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	}
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			*started = true
			return run(cmd, args)
		}
	}
	for _, sub := range c.Commands() {
		prepare(sub, started)
	}
}

// group marks a command that only holds others.
const group = "gqlkit-commands/group"

func noSuchCommand(c *cobra.Command) error {
	return Usage("%s has no such command; see %s --help", c.CommandPath(), c.CommandPath())
}

// withoutValue is the error without what was typed as a value: it may be a
// secret in the wrong place. Only this package's own flags say what is wrong
// without repeating it.
func withoutValue(err error) error {
	var value *pflag.InvalidValueError
	var unknown *pflag.NotExistError
	var syntax *pflag.InvalidSyntaxError
	var ours *Error
	switch {
	case errors.As(err, &value) && errors.As(value.Unwrap(), &ours):
		return Usage("--%s: %s", value.GetFlag().Name, ours.Message)
	case errors.As(err, &value) && value.GetFlag().Value.Type() == "bool":
		return Usage("--%s: write true or false", value.GetFlag().Name)
	case errors.As(err, &value):
		return Usage("--%s: this is no value of the kind it takes (%s)", value.GetFlag().Name, value.GetFlag().Value.Type())
	case errors.As(err, &unknown) && unknown.GetSpecifiedShortnames() != "":
		return Usage("unknown flag -%s", unknown.GetSpecifiedName()[:1])
	case errors.As(err, &syntax):
		return Usage("a flag is written as --name or --name=value")
	}
	return err
}

func (a *App) exitCode(code string) int {
	if exit := a.ExitCodes[code]; exit != 0 {
		return exit
	}
	if code == CodeInterrupted {
		return 130
	}
	if code == CodeUsage || code == CodeConfirm {
		return 2
	}
	return 1
}
