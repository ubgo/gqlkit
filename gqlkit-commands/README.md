# gqlkit-commands

The runner behind `gqlkit generate-commands`. It mounts a command list (`commands.gen.json`, generated from a GraphQL schema and a `commands.config.jsonc`) as commands under your app's own cobra root command. It only translates: command-line input into a GraphQL request (document and variables), and the answer into output (JSON, tables, YAML, other formats, paging) and documented exit codes, plus a machine-readable description for AI agents. Your app keeps its own flags, sign-in, token storage and version, and sends every request itself through `Options.Send`.

```go
package main

import (
	_ "embed"
	"net/http"
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

//go:embed gen/commands.gen.json
var list []byte

func main() {
	root := &cobra.Command{Use: "acme", Short: "Todos and users"}
	send := commands.HTTPSender("https://api.example.com/graphql", func(r *http.Request) error {
		r.Header.Set("Authorization", "Bearer "+os.Getenv("ACME_TOKEN"))
		return nil
	})
	app := commands.MustMount(root, list, commands.Options{Send: send})
	os.Exit(app.Run(os.Args[1:]))
}
```

Guides: [docs/commands](../docs/commands/). Worked example: [example-commands](../example-commands/).
