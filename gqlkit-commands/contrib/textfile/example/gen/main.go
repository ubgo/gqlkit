// Command gen writes the example's commands: go run ./gen
package main

import (
	"fmt"
	"os"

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
	return []cligen.Option{cligen.Hooks(cligen.Edit(texts)), cligen.Extensions(textfile.Extension())}
}

// texts: the Markdown of a page is long, so it may come from a file or stdin.
func texts(g *cligen.Graph) error {
	g.Op("createPage").Arg("markdown").Annotate(textfile.File())
	g.Op("createPage").Arg("title").Annotate(textfile.File())
	g.Op("updatePage").Arg("markdown").Annotate(textfile.File())
	return nil
}
