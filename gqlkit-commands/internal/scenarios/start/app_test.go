package start_test

import (
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/start"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/start/cmdlist"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round3-start", App: "acme", List: start.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{}, o)
		},
		Resolve: fake.Todos, Token: "tok-sentinel-r3", Steps: steps(),
	})
}
