// Command example is a small command line cligen makes: the schema's
// queries and mutations, describe for agents, and a search text that may come
// from a file or stdin.
//
//	ACME_URL=http://localhost:8080/graphql go run . projects list --kind APP
//	ACME_URL=http://localhost:8080/graphql go run . search list --text @query.txt
//	go run . describe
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
