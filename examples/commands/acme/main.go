// Command acme is the gqlkit-commands example: the mockapi test server as a
// command line. The app owns its root command, its --host flag, where the
// token comes from (ACME_TOKEN, never a flag) and how a request is sent (its
// own small Sender, which also traces); the generated commands are mounted
// under it, with one written in Go (todo stats). Package cmdlist is generated
// by gen/main.go: go run ./gen.
package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"examples/commands/acme/cmdlist"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

// defaultHost is where mockapi listens (task mockapi:run).
const defaultHost = "http://localhost:8081"

func main() {
	commands.End(newApp(os.Getenv, commands.Options{}).Execute(os.Args[1:]))
}

// newApp builds the app. getenv and opts are for tests (streams, terminal).
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API", Version: version}
	root.PersistentFlags().String("host", "", "server URL (also ACME_HOST; default "+defaultHost+")")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "acme", version)
			return err
		},
	})
	opts.Send = sender(getenv)
	opts.Version = version
	return cmdlist.MustMount(root, cmdlist.Code{TodoStatsCommand: todoStats}, opts)
}

// sender is acme's Send: a POST to <host>/query with the token from
// ACME_TOKEN and a client header. The host comes from --host, ACME_HOST or
// the default; the token is never a flag, so it never shows in argv.
// ds:def id=acme-sender-6t4qkz2p
func sender(getenv func(string) string) commands.Sender {
	return func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
		if getenv("ACME_TRACE") == "1" {
			// Not req.Variables: they hold real secrets here.
			if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "trace: %s: %s\n", req.Command, req.Document); err != nil {
				return nil, err
			}
		}
		host, err := cmd.Flags().GetString("host")
		if err != nil {
			return nil, err
		}
		host = strings.TrimRight(cmp.Or(host, getenv("ACME_HOST"), defaultHost), "/")
		send := commands.HTTPSender(host+"/query", func(r *http.Request) error {
			r.Header.Set("X-Acme-Client", "acme-cli/"+version)
			if tok := getenv("ACME_TOKEN"); tok != "" {
				r.Header.Set("Authorization", "Bearer "+tok)
			}
			return nil
		})
		return send(ctx, cmd, req)
	}
}

// counts is one row of the stats.
type counts struct {
	Open int `json:"open"`
	Done int `json:"done"`
}

// statsPage is how many todos one request of todo stats asks for.
const statsPage = 100

// todoStats counts open and done todos, in total or per user. It sends the
// request of the generated `todo list` for every page: the next offset counts
// the rows that came, and an empty page is the end.
// ds:def id=acme-todostats-3nq8vx5r
func todoStats(c *commands.Ctx, in cmdlist.TodoStatsInput) error {
	var total counts
	per := map[string]*counts{}
	for offset := 0; ; {
		page := cmdlist.PaginationInput{Limit: commands.Ptr(statsPage), Offset: commands.Ptr(offset)}
		rows, err := commands.Do(c, cmdlist.TodoListOp, cmdlist.TodoListVars{Pagination: &page})
		if err != nil {
			return err // an answer with errors too: a count of some is no count
		}
		if len(rows) == 0 {
			break
		}
		offset += len(rows)
		for _, t := range rows {
			if per[t.User.Name] == nil {
				per[t.User.Name] = &counts{}
			}
			per[t.User.Name].add(t.Done)
			total.add(t.Done)
		}
	}
	if in.ByUser {
		return commands.Print(c, per)
	}
	return commands.Print(c, total)
}

func (c *counts) add(done bool) {
	if done {
		c.Done++
	} else {
		c.Open++
	}
}
