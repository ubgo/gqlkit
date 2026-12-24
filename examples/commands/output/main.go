// Command acme-env is the output example of gqlkit-commands: a project's
// variables (some secret) and API tokens as a command line, against the fake
// API in package fakeapi (go run ./fakeapi/serve). Package cmdlist is generated
// by gen/main.go: go run ./gen.
//
// What the app adds in Go: a table column, a Markdown format, a debug log of
// answers that skips sensitive ones, and a mask mode for agents
// (ACME_ENV_AGENT=1).
package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"examples/commands/output/cmdlist"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Environment variables acme-env reads.
const (
	envHost  = "ACME_ENV_HOST"  // the API's URL; --host wins
	envAgent = "ACME_ENV_AGENT" // "1": mask every secret in every format
	envLog   = "ACME_ENV_LOG"   // "1": log each answer on stderr
)

// on is the value that switches an environment flag on.
const on = "1"

// defaultHost is where go run ./fakeapi/serve listens.
const defaultHost = "http://localhost:8094"

func main() {
	commands.End(newApp(os.Getenv, commands.Options{}).Execute(os.Args[1:]))
}

// newApp builds the app. getenv and opts are for tests (streams, clock).
// ds:def id=newapp-y2vzvm6q
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "acme-env", Short: "Variables and API tokens of a project"}
	root.PersistentFlags().String("host", "", "API URL (also "+envHost+"; default "+defaultHost+")")
	opts.Send = sender(getenv, root)
	// The agent mode: on while ACME_ENV_AGENT=1. It masks over
	// --show-secrets and over commands that print secrets on purpose.
	opts.MaskSecrets = func() bool { return getenv(envAgent) == on }
	return cmdlist.MustMount(root, cmdlist.Code{VariableEnvironments: environments, VariableMarkdown: markdown}, opts)
}

// sender posts to <host>/query. With ACME_ENV_LOG=1 it logs each answer
// on stderr, except the answer of a Sensitive command (variable export,
// token create), which holds secrets on purpose.
func sender(getenv func(string) string, root *cobra.Command) commands.Sender {
	return func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
		flag, err := cmd.Flags().GetString("host")
		if err != nil {
			return nil, err
		}
		host := cmp.Or(flag, getenv(envHost), defaultHost)
		res, err := commands.HTTPSender(strings.TrimRight(host, "/")+"/query", nil)(ctx, cmd, req)
		if getenv(envLog) == on && res != nil {
			logAnswer(root.ErrOrStderr(), req, res)
		}
		return res, err
	}
}

// logAnswer writes one debug line: the command and its answer, or a note
// in place of a sensitive answer. The log is best effort: a failed write
// must not fail the command, so its error is dropped.
// ds:def id=loganswer-v9htv5g9
func logAnswer(w io.Writer, req commands.Request, res *commands.Response) {
	line := fmt.Sprintf("log: %s: %s\n", req.Command, res.Data)
	if req.Sensitive {
		line = fmt.Sprintf("log: %s: answer not logged (sensitive)\n", req.Command)
	}
	_, _ = io.WriteString(w, line)
}

// environments is the column ENVIRONMENTS of variable list: the names of the
// environments that see the variable.
// ds:def id=environments-762ckzv6
func environments(row cmdlist.VariableListRow) string {
	names := make([]string, len(row.Environments))
	for i, e := range row.Environments {
		names[i] = e.Name
	}
	return strings.Join(names, ",")
}

// markdown is the format markdown of variable list: a Markdown table. It gets
// the rows with their types; a secret in them prints as [redacted] unless the
// function calls Reveal.
// ds:def id=markdown-px5bxrqp
func markdown(w io.Writer, rows []cmdlist.VariableListRow) error {
	if _, err := io.WriteString(w, "| Key | Secret | Environments |\n|---|---|---|\n"); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := fmt.Fprintf(w, "| `%s` | %t | %s |\n", r.Key, r.Secret, environments(r)); err != nil {
			return err
		}
	}
	return nil
}
