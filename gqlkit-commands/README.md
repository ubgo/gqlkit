# gqlkit-commands

The library behind command lines generated from a GraphQL schema. The generator, `commandgen` in the `gqlkit` module, writes plain Go from your schema and your hooks: one function per command, which registers its flags, reads them, checks them, fills what your app knows and sends one request. This module holds what only a run can know: sending, output, questions, paging, masking and errors.

```go
package main

import (
	"net/http"
	"os"

	"example.com/acme/cmdlist" // written by go run ./gen
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

func main() {
	root := &cobra.Command{Use: "acme", Short: "Todos and users"}
	send := commands.HTTPSender("https://api.example.com/graphql", func(r *http.Request) error {
		r.Header.Set("Authorization", "Bearer "+os.Getenv("ACME_TOKEN"))
		return nil
	})
	app := cmdlist.MustMount(root, cmdlist.Code{}, commands.Options{Send: send})
	commands.End(app.Execute(os.Args[1:]))
}
```

Five rules hold for every command:

- A flag a person typed is sent or refused, never dropped.
- Every failure is one JSON line on stderr, with a fixed exit code and without the run's secrets.
- Secret fields are masked in one place, before `--jq` and every format.
- Numbers keep every digit.
- Nothing is sent before every check has passed, and a change is never sent twice.

Start with [Getting started](../docs/commands/getting-started.md); the [overview](../docs/commands/README.md) lists every guide. [`internal/sample`](internal/sample) is a whole generated package to read. Coming from v0.1.2: [what changes](../docs/commands/upgrading.md).
