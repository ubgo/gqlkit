// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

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
	return []cligen.Option{cligen.Hooks(cligen.Edit(names))}
}

// names: the schema has a query and a mutation called ping, and two commands
// cannot have one name.
func names(g *cligen.Graph) error {
	g.Op("mutation ping").Command = "ping-write"
	return nil
}
