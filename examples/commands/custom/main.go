// Command widgets is a command line for the widgets API of
// schema.graphqls, built with gqlkit-commands. It shows every Go
// extension point of the runner: a value answered in Go with a lookup,
// commands added, replaced and wrapped in Go, a passthrough command, hooks
// before and after each request, and the mount options (renamed flags,
// the clash prefix, streams and clock for tests).
//
// Try it against the in-memory API: `go run ./cmd/fakeapi` in one
// terminal, then `go run . widget list` in another.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

	"examples/commands/custom/cmdlist"
	"examples/commands/custom/names"
)

// Environment variables the app reads.
const (
	envHost      = "WIDGETS_HOST"
	envWorkspace = "WIDGETS_WORKSPACE"
	envProject   = "WIDGETS_PROJECT"
	envAudit     = "WIDGETS_AUDIT"
)

// defaultHost is where `go run ./cmd/fakeapi` listens.
const defaultHost = "http://127.0.0.1:8099"

func main() {
	os.Exit(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))
}

// newApp builds the app; getenv and opts let tests set the environment,
// the streams, the terminal and the clock.
// ds:def id=custom-newapp-kjz3yan4
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "widgets", Short: "Widgets of a workspace"}
	host := strings.TrimRight(getenv(envHost), "/")
	if host == "" {
		host = defaultHost
	}
	opts.Send = commands.HTTPSender(host+"/query", nil)
	opts.Value = appValue(getenv)
	opts.Flags = map[string]commands.FlagName{
		commandspec.FlagDryRun: {Short: "n"}, // -n as well as --dry-run
		commandspec.FlagJSON:   {Off: true},  // -o json is enough
		// Scripts pass -y to every command; it answers yes where a command
		// asks and does nothing elsewhere.
		commandspec.FlagYes: {Everywhere: true},
	}
	opts.ClashPrefix = "x-" // widget export keeps --output for the API
	app := commands.MustMount(root, cmdlist.List(), opts)
	app.Handle(names.CommandWhereami, whereami)
	app.Handle(names.CommandShow, showWidget)
	app.Handle(names.CommandExists, widgetExists)
	app.Handle(names.CommandRotateKey, rotateKey)
	app.Handle(names.CommandExec, execProgram)
	app.Wrap(names.CommandDelete, deleteWidget)
	app.Hook(names.HookAudit, audit(getenv, app))
	app.Hook(names.HookCheckKey, checkKey, commands.NeedsSecrets)
	app.Hook(names.HookSpelling, spelling)
	return app
}

// appValue answers values from the app's side: the workspace from
// WIDGETS_WORKSPACE, and the signed-in user from the API with
// commands.Query. Anything else is left to the list (flag, default,
// fallback).
// ds:def id=custom-appvalue-v4vahuf8
func appValue(getenv func(string) string) commands.ValueFunc {
	return func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
		switch name {
		case names.ValueWorkspace:
			ws := getenv(envWorkspace)
			return ws, ws != "", nil
		case names.ValueMe:
			data, err := commands.Query(ctx, "query { me { id } }", nil)
			if err != nil {
				return "", false, err // commands.ErrDryRun included: return it as it is
			}
			var answer struct{ Me struct{ ID string } }
			if err := json.Unmarshal(data, &answer); err != nil {
				return "", false, err
			}
			return answer.Me.ID, answer.Me.ID != "", nil
		}
		return "", false, nil
	}
}

// usage is the exit-2 error a handler returns for wrong arguments.
func usage(format string, args ...any) error {
	return commands.Exit(commandspec.ExitUsage, commandspec.CodeUsage, fmt.Sprintf(format, args...))
}
