// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/describe"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/dryrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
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

// options: describe with the extensions whose marks it shows.
func options() []cligen.Option {
	return []cligen.Option{
		cligen.Hooks(cligen.Edit(marks)),
		cligen.Extensions(describe.Extension(), confirm.Extension(), dryrun.Extension(), secret.Extension(), textfile.Extension()),
	}
}

func marks(g *cligen.Graph) error {
	g.Op("deletePage").Annotate(confirm.Ask("Delete page {id}?"))
	g.Op("setPin").Arg("pin").Annotate(secret.Stdin())
	g.Op("createPage").Arg("markdown").Annotate(textfile.File())
	return nil
}
