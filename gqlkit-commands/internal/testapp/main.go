// Command testapp is the smallest app on the runner: it mounts any command
// list (the file named by TESTAPP_LIST) on a bare root command and sends
// every request to TESTAPP_URL. The paging and robustness suites build it
// and run it as a real binary against a server in the test process.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitSetup is the exit code when the list cannot be read or mounted (a
// test bug, not a runner exit).
const exitSetup = 70

func main() {
	b, err := os.ReadFile(os.Getenv("TESTAPP_LIST"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "testapp:", err)
		os.Exit(exitSetup)
	}
	l, err := commandspec.ParseList(b)
	if err != nil {
		fmt.Fprintln(os.Stderr, "testapp:", err)
		os.Exit(exitSetup)
	}
	root := &cobra.Command{Use: l.App.Name, Short: l.App.Summary}
	app, err := commands.Mount(root, b, commands.Options{Send: commands.HTTPSender(os.Getenv("TESTAPP_URL"), nil)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "testapp:", err)
		os.Exit(exitSetup)
	}
	os.Exit(app.Run(os.Args[1:]))
}
