package bits_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/bits"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/bits/cmdlist"
	comma "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/bits/cmdlist_comma"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func TestScenario(t *testing.T) {
	lists := bits.Lists()
	h.Play(t, &h.Scenario{
		Name: "round8-bits", App: "bits", List: lists[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{
				NIsFive:  func(a cmdlist.ActArgs) bool { return *a.N == 5 },
				IDIsFive: func(a cmdlist.ActOnArgs) bool { return a.ID != nil && *a.ID == "5" },
			}, o)
		},
		Resolve: Resolve(), Probes: bitsProbes(), Steps: slices.Concat(bitsInputs(), bitsQuestions(), bitsOutput(), bitsRuns()),
	}, &h.Scenario{Name: "round8-bits-comma", App: "bits", List: lists[1], Mount: atCommas, Resolve: Resolve(), Steps: []h.Step{
		h.Ln("ok: a list of text split at commas", "echo --tags a,b").Exits(0).Sends(`{"tags":["a","b"]}`),
	}})
}

// atCommas splits every list at commas.
func atCommas(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
	return comma.Mount(root, comma.Code{}, o)
}
