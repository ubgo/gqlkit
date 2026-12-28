// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/describe"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/textfile"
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
	return []cligen.Option{cligen.Hooks(cligen.Edit(names), cligen.Edit(texts)), cligen.Extensions(describe.Extension(), textfile.Extension())}
}

// names: the schema has a query and a mutation called ping, and two commands
// cannot have one name.
func names(g *cligen.Graph) error {
	g.Op("mutation ping").Command = "ping-write"
	return nil
}

// texts: a search text may be long, so it may come from a file (@path) or
// stdin (-). describe prints every command as JSON, for a program or an agent.
func texts(g *cligen.Graph) error {
	g.Op("search").Arg("text").Annotate(textfile.File())
	return nil
}
