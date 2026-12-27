// Command example has the one extension fill.
package main

import (
	"encoding/json"
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill/example/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

func main() {
	os.Exit(run(&commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient(os.Getenv("ACME_URL")), nil
	}}, os.Args[1:]))
}

// values are the arguments that need no flag.
type values struct{ app *commands.App }

// WorkspaceID asks the server which workspace the key is for.
func (v values) WorkspaceID(cmd *cobra.Command) (string, error) {
	body, err := v.app.Send(cmd, commands.Request{Document: "query { me { workspaceId } }"})
	if err != nil {
		return "", err
	}
	var answer struct {
		Data struct{ Me struct{ WorkspaceID string } }
	}
	err = json.Unmarshal(body, &answer)
	return answer.Data.Me.WorkspaceID, err
}

// Project is the root command's --project, else ACME_PROJECT.
func (v values) Project(cmd *cobra.Command) (string, error) {
	project, err := cmd.Flags().GetString("project")
	if err != nil || project != "" {
		return project, err
	}
	if project = os.Getenv("ACME_PROJECT"); project == "" {
		return "", commands.Usage("no project: give --project or set ACME_PROJECT")
	}
	return project, nil
}

func run(app *commands.App, args []string) int {
	root := &cobra.Command{Use: "acme"}
	root.PersistentFlags().String("project", "", "the project (else ACME_PROJECT)")
	cmdlist.AddTo(root, app, values{app})
	return app.Run(root, args)
}
