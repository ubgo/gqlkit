// Command widgets is a command line for the widgets API of schema.graphqls,
// built with gqlkit-commands. It shows where an app's own Go goes in: values
// the commands are filled with, a wrapper, commands written in Go, a table
// column, and a Sender that logs and that tells a refused change.
//
// Try it against the in-memory API: `go run ./cmd/fakeapi` in one terminal,
// then `go run . widget list` in another.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"

	"examples/commands/custom/cmdlist"
)

// Environment variables the app reads.
const (
	envHost      = "WIDGETS_HOST"
	envWorkspace = "WIDGETS_WORKSPACE"
	envAudit     = "WIDGETS_AUDIT"
	envAgent     = "WIDGETS_AGENT"
)

// defaultHost is where `go run ./cmd/fakeapi` listens.
const defaultHost = "http://127.0.0.1:8099"

func main() {
	commands.End(newApp(os.Getenv, commands.Options{}).Execute(os.Args[1:]))
}

// newApp builds the app; getenv and opts let tests set the environment, the
// streams, the terminal and the clock.
// ds:def id=custom-newapp-kjz3yan4
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "widgets", Short: "Widgets of a workspace"}
	root.PersistentFlags().StringP("workspace", "w", "", "workspace id (also "+envWorkspace+"; default: the API key's)")
	root.PersistentFlags().String("project", "main", "project slug")

	a := &app{getenv: getenv}
	opts.Send = a.send
	// An agent sees no secret, whatever flags it passes.
	opts.MaskSecrets = func() bool { return getenv(envAgent) == "1" }
	return cmdlist.MustMount(root, a.code(), opts)
}

// app is what the app's Go shares.
type app struct{ getenv func(string) string }

// code is the app's Go that the generated commands call. A function that is
// missing or of another type does not compile, or is refused by Mount.
// ds:def id=custom-code-7rk2mwq9
func (a *app) code() cmdlist.Code {
	return cmdlist.Code{
		// Values the commands are filled with.
		WorkspaceID: a.workspaceID, ProjectID: a.projectID, Me: me,
		// Around the generated commands.
		WorkspaceTitle: a.workspaceTitle, AroundDelete: aroundDelete, WidgetURL: widgetURL,
		// Commands written in Go.
		WhereamiCommand: a.whereami, WidgetExistsCommand: a.widgetExists,
		WidgetRotateKeyCommand: a.rotateKey, WidgetEnvCommand: a.widgetEnv, ExecCommand: a.exec,
	}
}

// send sends every request: the generated commands', the lookups' and those of
// the commands written in Go. With WIDGETS_AUDIT=1 it says which on stderr.
// ds:def id=custom-send-592k85gm
func (a *app) send(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
	if a.getenv(envAudit) == "1" {
		// Never the variables: they hold real secrets here.
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "audit: %s (%s)\n", req.Command, req.Kind); err != nil {
			return nil, err
		}
	}
	host := cmp.Or(strings.TrimRight(a.getenv(envHost), "/"), defaultHost)
	resp, err := commands.HTTPSender(host+"/query", nil)(ctx, cmd, req)
	if err != nil {
		return nil, err
	}
	return refused(resp)
}

// refused makes an error of a change the API refuses in its answer. Without it
// such a run would print the answer and be exit 0.
// ds:def id=custom-refused-4tq8vn2c
func refused(resp *commands.Response) (*commands.Response, error) {
	var answer map[string]json.RawMessage // by root field
	if err := json.Unmarshal(resp.Data, &answer); err != nil || len(resp.Errors) > 0 {
		return resp, nil // no data, or the server says itself what is wrong
	}
	for _, field := range answer {
		var payload struct {
			UserErrors []struct{ Message string }
		}
		if json.Unmarshal(field, &payload) == nil && len(payload.UserErrors) > 0 {
			return nil, commands.Exit(commands.ExitConflict, commands.CodeConflict, "the API refused the change: "+payload.UserErrors[0].Message)
		}
	}
	return resp, nil
}
