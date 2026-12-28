// Command example has the extension describe, beside confirm, dryrun, secret
// and textfile, whose marks it shows.
//
//	go run . describe | jq '.commands[].path'
//	go run . describe pages create
package main

import (
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/describe/example/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

func main() {
	os.Exit(run(&commands.App{Client: client, ExitCodes: map[string]int{"not_found": 5}}, os.Args[1:]))
}

func client(*cobra.Command) (*graphqlclient.Client, error) {
	return graphqlclient.NewClient(os.Getenv("ACME_URL")), nil
}

func run(app *commands.App, args []string) int {
	return app.Run(newRoot(app), args)
}

// newRoot is the program's command tree.
func newRoot(app *commands.App) *cobra.Command {
	root := &cobra.Command{Use: "acme", Short: "The Acme command line"}
	root.PersistentFlags().String("profile", "default", "the profile to sign in with")
	cmdlist.AddTo(root, app)
	// A command of the program's own is described with its flags.
	version := &cobra.Command{Use: "version", Short: "Print the version", RunE: func(*cobra.Command, []string) error { return app.Print("1.0.0") }}
	version.Flags().Bool("short", false, "only the number")
	root.AddCommand(version)
	return root
}
