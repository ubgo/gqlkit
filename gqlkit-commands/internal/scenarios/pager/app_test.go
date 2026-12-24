package pager_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/pager"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/pager/cmdlist"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Allowed: sweepAllows, Name: "round8-pager", App: "pager", List: pager.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{}, o)
		},
		Resolve: Resolve, Probes: pagerProbes(), Steps: slices.Concat(pagerEnds(), pagerStarts(), pagerSelects(), pagerRuns()),
	})
}
