// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
)

func main() {
	if err := cligen.Generate(config("."), options()...); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func config(root string) cligen.Config {
	return cligen.Config{Schema: []string{root + "/schema.graphql"}, Output: root + "/cmdlist"}
}

func options() []cligen.Option {
	return []cligen.Option{
		cligen.Hooks(cligen.Edit(func(g *cligen.Graph) error {
			g.Op("exportProject").Command = "projects export"
			g.Op("exportProject").Arg("project").Annotate(fill.With("Project"))
			return nil
		})),
		cligen.Extensions(fill.Extension(fill.Every("workspaceId", "WorkspaceID"))),
	}
}
