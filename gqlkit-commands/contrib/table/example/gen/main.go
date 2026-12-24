// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table"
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
	return []cligen.Option{cligen.Hooks(cligen.Edit(tables)), cligen.Extensions(table.Extension())}
}

func tables(g *cligen.Graph) error {
	g.Op("projects").
		Select("id name size owner { name } environments { slug }").
		Annotate(table.Columns("id", "name", "size", "OWNER=owner.name", "ENVIRONMENTS=environments.slug"))
	g.Op("search").Annotate(table.Rows("hits", "id", "name"))
	g.Op("project").Annotate(table.Columns("id", "name"))
	return nil
}
