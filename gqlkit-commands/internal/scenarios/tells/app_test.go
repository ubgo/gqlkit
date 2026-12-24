package tells_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/tells"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/tells/cmdlist"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round9-tells", App: "tells", List: tells.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{Org: func(*commands.Ctx) (commands.ID, error) { return "main", nil }}, o)
		},
		Resolve: fake.Answer(nil), Token: "tok-sentinel-r9t", Probes: tellsProbes(), Steps: slices.Concat(tellsValues(), tellsPaths(), tellsNames()),
	})
}
