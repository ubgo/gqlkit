package examples_test

import (
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/examples"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/examples/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round4-examples", App: "acme", List: examples.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			code := cmdlist.Code{TodoStatsCommand: stats}
			if r.Env("DRIFTED") == "1" {
				code.TodoStatsCommand = nil
			}
			return cmdlist.Mount(root, code, o)
		},
		Root: func(root *cobra.Command) { root.PersistentFlags().String("host", "", "server URL") },
		Resolve: func(c *h.Call) any {
			switch c.Mode {
			case "404":
				return h.Raw{Status: 404, Body: "404 page not found", Type: "text/plain"}
			case "bodyerr":
				return h.Raw{Status: 400, Body: `{"error":{"code":"BAD","message":"nope"}}`}
			}
			return fake.Todos(c)
		},
		InSecrets: map[string]string{"message": "hunter2sentinel", "message2": "Topsecret.Reason_4"}, Token: "tok-sentinel-r4", Steps: steps(),
	})
}

type counts struct {
	Open int `json:"open"`
	Done int `json:"done"`
}

func (c *counts) add(done bool) {
	if done {
		c.Done++
		return
	}
	c.Open++
}

// stats counts the todos, by user when asked to.
func stats(c *commands.Ctx, in cmdlist.TodoStatsInput) error {
	todos, err := commands.Do(c, cmdlist.TodoListOp, cmdlist.TodoListVars{Pagination: &cmdlist.PaginationInput{Limit: commandspec.Ptr(100)}})
	if err != nil {
		return err
	}
	var total counts
	per := map[string]*counts{}
	for _, t := range todos {
		total.add(t.Done)
		if per[t.User.Name] == nil {
			per[t.User.Name] = &counts{}
		}
		per[t.User.Name].add(t.Done)
	}
	if in.ByUser {
		return commands.Print(c, per)
	}
	return commands.Print(c, total)
}
