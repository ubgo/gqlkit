// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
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
	return []cligen.Option{cligen.Hooks(cligen.Edit(secrets)), cligen.Extensions(secret.Extension())}
}

func secrets(g *cligen.Graph) error {
	g.Op("setVariable").Arg("value").Annotate(secret.Stdin())
	g.Op("changePin").Arg("pin").Annotate(secret.Stdin())
	g.Op("changePin").Arg("old").Annotate(secret.Stdin())
	g.Op("variables").Select("key value history { value at }").Annotate(secret.Fields("value", "history.value"))
	return nil
}
