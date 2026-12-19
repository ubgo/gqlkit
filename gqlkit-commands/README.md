# gqlkit-commands

The runner behind `gqlkit generate-commands`: it turns a command list
(`commands.gen.json`, generated from a GraphQL schema and a
`commands.config.jsonc`) into a full command-line app with sign-in, profiles,
shared values, output formats, paging, documented exit codes and a
machine-readable description for AI agents.

```go
package main

import (
	"os"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"

	"example.com/acme/cli/gen"
)

func main() { os.Exit(commands.New(gen.List).Run(os.Args[1:])) }
```

Guides: [docs/commands](../docs/commands/).
