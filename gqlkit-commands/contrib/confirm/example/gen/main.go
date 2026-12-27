// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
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
	return []cligen.Option{cligen.Hooks(cligen.Edit(questions)), cligen.Extensions(confirm.Extension())}
}

func questions(g *cligen.Graph) error {
	g.Op("deleteProject").Annotate(confirm.Ask("Delete project {id}?"))
	// Only when --drop is true; argDrop is the flag's variable in the command.
	g.Op("moveProject").Annotate(confirm.Ask("Move {id} to {to} and drop the copy?").If("*argDrop"))
	return nil
}
