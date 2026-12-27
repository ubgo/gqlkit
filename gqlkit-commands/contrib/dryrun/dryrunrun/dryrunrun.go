// Package dryrunrun is --dry-run of the commands with contrib/dryrun, and of
// those written by hand.
package dryrunrun

import (
	"log/slog"
	"maps"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

const name = "dry-run"

// Flag adds --dry-run to a command's flags.
func Flag(flags *pflag.FlagSet) { flags.Bool(name, false, "print the request, send nothing") }

// On reports whether the command was given --dry-run.
func On(cmd *cobra.Command) bool {
	on, err := cmd.Flags().GetBool(name)
	return err == nil && on
}

// Print prints a request in place of sending it, and refuses one that cannot be
// sent. A variable that is a slog.LogValuer is shown as that says, which is how
// Go hides a secret.
func Print(app *commands.App, r commands.Request) error {
	variables := map[string]any{}
	for key, v := range maps.All(r.Variables) {
		if hidden, ok := v.(slog.LogValuer); ok {
			v = hidden.LogValue().Any()
		}
		variables[key] = v
	}
	text, err := commands.JSON(map[string]any{"document": r.Document, "variables": variables})
	if err != nil {
		return commands.Usage("%v", err)
	}
	return app.PrintBody(append(text, '\n'))
}
