// Command example has the one extension dryrun.
package main

import (
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/dryrun/example/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

func main() {
	os.Exit(run(&commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient(os.Getenv("ACME_URL")), nil
	}}, os.Args[1:]))
}

func run(app *commands.App, args []string) int {
	root := &cobra.Command{Use: "acme"}
	cmdlist.AddTo(root, app)
	return app.Run(root, args)
}
