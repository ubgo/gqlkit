// Command testapp is the smallest app on the runner: it mounts any command
// list (the file named by TESTAPP_LIST, the list a test generated, written
// as JSON so one binary serves every list) on a bare root command and
// sends every request to TESTAPP_URL. The paging and robustness suites
// build it and run it as a real binary against a server in the test
// process. TESTAPP_MASK=1 turns the app's mask mode on. A list that
// declares the added commands "probe secret" (Ctx.ReadSecret, its stdin
// flag token-stdin), "probe confirm" (Ctx.Confirm) or "probe watch" (runs
// until Ctrl-C, then prints a summary) gets their handlers, for the prompt
// and interrupt suites. TESTAPP_CATCH=1 has the app catch SIGTERM itself
// and go on. TESTAPP_EXIT=1 ends it with os.Exit, not End.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitSetup is the exit code when the list cannot be read or mounted (a
// test bug, not a runner exit).
const exitSetup = 70

func main() {
	b, err := os.ReadFile(os.Getenv("TESTAPP_LIST"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "testapp:", err)
		os.Exit(exitSetup)
	}
	var l commandspec.List
	if err := json.Unmarshal(b, &l); err != nil {
		fmt.Fprintln(os.Stderr, "testapp:", err)
		os.Exit(exitSetup)
	}
	root := &cobra.Command{Use: l.App.Name, Short: l.App.Summary}
	opts := commands.Options{Send: commands.HTTPSender(os.Getenv("TESTAPP_URL"), nil)}
	if os.Getenv("TESTAPP_MASK") == "1" {
		opts.MaskSecrets = func() bool { return true }
	}
	app, err := commands.Mount(root, &l, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "testapp:", err)
		os.Exit(exitSetup)
	}
	probes(app, &l)
	if _, ok := l.Output.Formats[stuckFormat]; ok {
		app.Format(stuckFormat, stuck)
	}
	if os.Getenv("TESTAPP_CATCH") == "1" {
		signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
	}
	code := app.Run(os.Args[1:])
	if os.Getenv("TESTAPP_EXIT") == "1" {
		os.Exit(code) // as an app that does not call End
	}
	commands.End(code)
}

// stuckFormat is a Go format that never ends and does not look at what its
// writes return.
const stuckFormat = "stuck"

func stuck(w io.Writer, _ any) error {
	// What it writes to w shows only once it is whole: a test sees by this
	// that it runs.
	_, _ = fmt.Fprintln(os.Stdout, "stuck")
	for {
		_, _ = fmt.Fprintln(w, "stuck")
		time.Sleep(time.Millisecond)
	}
}

// probes registers the handlers of the probe commands the list declares.
func probes(app *commands.App, l *commandspec.List) {
	handlers := map[string]commands.Handler{
		"probe secret": func(c *commands.Ctx) error {
			s, err := c.ReadSecret("Token:", "token-stdin")
			if err != nil {
				return err
			}
			return c.Print(map[string]any{"length": len(s)})
		},
		"probe watch": func(c *commands.Ctx) error {
			if _, err := fmt.Fprintln(c.Stdout, "watching"); err != nil {
				return err
			}
			<-c.Done()
			return c.Print(map[string]any{"seen": 3})
		},
		"probe confirm": func(c *commands.Ctx) error {
			if err := c.Confirm("Go ahead?"); err != nil {
				return err
			}
			return c.Print(map[string]any{"confirmed": true})
		},
	}
	for _, c := range l.Commands {
		if h, ok := handlers[c.Name]; ok && c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
			app.Handle(c.Name, h)
		}
	}
}
