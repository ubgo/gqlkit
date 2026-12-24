// Command example is the smallest command line cligen makes: the schema's
// queries and mutations, and nothing of its own.
//
//	ACME_URL=http://localhost:8080/graphql go run . projects list --kind app
package main

import (
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/example/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

func main() {
	os.Exit(run(&commands.App{Client: client, ExitCodes: map[string]int{"not_found": 5}}, os.Args[1:]))
}

func client(*cobra.Command) (*graphqlclient.Client, error) {
	url := os.Getenv("ACME_URL")
	if url == "" {
		return nil, commands.Usage("set ACME_URL to the server's address")
	}
	return graphqlclient.NewClient(url, graphqlclient.WithAuthToken(os.Getenv("ACME_TOKEN"))), nil
}

func run(app *commands.App, args []string) int {
	root := &cobra.Command{Use: "acme", Short: "The Acme command line"}
	cmdlist.AddTo(root, app)
	return app.Run(root, args)
}
