package commands

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// The error codes of this package. App.ExitCodes may give each an exit code.
const (
	// CodeError is a failure without a code of its own: exit 1.
	CodeError = "error"
	// CodeUsage is a command used wrongly: exit 2.
	CodeUsage = "usage"
	// CodeUnavailable is a server that could not be reached: exit 1.
	CodeUnavailable = "unavailable"
)

// Error is a failure of a command. Run writes it to stderr as one JSON line.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Exit is the exit code.
	Exit int `json:"exit"`
	// Body is what the server sent: Run prints it to stdout.
	Body []byte `json:"-"`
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

// Run runs the command line and returns the program's exit code. What cobra
// refuses before a command starts is wrong use, in cobra's own words.
func (a *App) Run(root *cobra.Command, args []string) int {
	root.SetArgs(append([]string{}, args...)) // nil would be those of the process
	root.SetIn(a.In())
	root.SetOut(a.Out())
	root.SetErr(a.Err())
	root.SilenceErrors, root.SilenceUsage = true, true
	started := false
	root.InitDefaultCompletionCmd(args...) // Execute would add it later, unwatched
	watch(root, &started)
	err := root.Execute()
	if err == nil {
		return 0
	}
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: CodeError, Message: err.Error()}
		if !started {
			e.Code = CodeUsage
		}
	}
	shown := *e
	if e.Message != "" {
		shown.Message = err.Error() // with what the project wrapped around it
	}
	if shown.Exit == 0 {
		shown.Exit = a.exitCode(shown.Code)
	}
	if len(shown.Body) > 0 {
		_ = a.PrintBody(shown.Body) // the exit code is an error's already
	}
	if shown.Message != "" {
		line, _ := JSON(shown)
		_, _ = fmt.Fprintln(a.Err(), string(line))
	}
	return shown.Exit
}

// watch notes in started that a command below c runs, or a hook before it.
func watch(c *cobra.Command, started *bool) {
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			*started = true
			return run(cmd, args)
		}
	}
	for _, hook := range []*func(*cobra.Command, []string) error{&c.PersistentPreRunE, &c.PreRunE} {
		if run := *hook; run != nil {
			*hook = func(cmd *cobra.Command, args []string) error {
				err := run(cmd, args)
				*started = err != nil // cobra looks at the required flags after them
				return err
			}
		}
	}
	for _, sub := range c.Commands() {
		watch(sub, started)
	}
}

func (a *App) exitCode(code string) int {
	if exit := a.ExitCodes[code]; exit != 0 {
		return exit
	}
	if code == CodeUsage {
		return 2
	}
	return 1
}
