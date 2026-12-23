// Command acme is a command line for the mock todo API.
package main

// ds:def id=startmain-qpr83tq5 span=+29
import (
	"net/http"
	"os"

	"example.com/acme/cmdlist"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// endpoint is where mockapi listens (task mockapi:run).
var endpoint = "http://localhost:8081/query"

func main() {
	commands.End(run(os.Args[1:], commands.Options{}))
}

// run builds the app and runs one command line. main passes no options;
// a test passes its own streams, terminal and clock.
func run(args []string, opts commands.Options) int {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API"}
	opts.Send = commands.HTTPSender(endpoint, func(r *http.Request) error {
		if tok := os.Getenv("ACME_TOKEN"); tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		return nil
	})
	app := commands.MustMount(root, cmdlist.List(), opts)
	return app.Run(args)
}
